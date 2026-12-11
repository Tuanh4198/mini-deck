package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"log"
	"net/http"
	"runtime"
	"sync"
	"time"
)

// "Màn hình phụ": the phone shows the virtual monitor live.
//   POST /screen/on   attach the virtual monitor (windows can be dragged onto it)
//   POST /screen/off  detach it; its windows return to the laptop screen
//   GET  /screen/state {installed, on}
//   GET  /screen/stream  8-byte header (width, height) then [4-byte length][H.264 access unit]…;
//                        a zero length is a keep-alive. Only one viewer at a time.
// Nothing runs while nobody watches; an attached monitor nobody watched for idleDetach is removed.

const (
	frameInterval = time.Second / 30
	keepAliveIdle = 2 * time.Second
	idleDetach    = 5 * time.Minute
	retryCapture  = 500 * time.Millisecond
	bitsPerPixel  = 4 // bitrate = w*h*4 bit/s: ~4.5 Mbit/s at 1560x720
)

var screen struct {
	sync.Mutex
	stop       chan struct{} // closes the current viewer's stream
	lastViewer time.Time
	viewing    bool
}

func handleScreenState(w http.ResponseWriter, _ *http.Request) {
	writeJSONResponse(w, map[string]bool{"installed": virtualInstalled(), "on": virtualDisplay() != ""})
}

func handleScreenOn(w http.ResponseWriter, _ *http.Request) {
	if err := attachVirtual(); err != nil {
		log.Printf("screen on: %v", err)
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	screen.Lock()
	screen.lastViewer = time.Now()
	screen.Unlock()
	writeJSONResponse(w, map[string]bool{"on": true})
}

func handleScreenOff(w http.ResponseWriter, _ *http.Request) {
	stopViewer()
	if err := detachVirtual(); err != nil {
		log.Printf("screen off: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSONResponse(w, map[string]bool{"on": false})
}

func stopViewer() {
	screen.Lock()
	if screen.stop != nil {
		close(screen.stop)
		screen.stop = nil
	}
	screen.Unlock()
}

func handleScreenStream(w http.ResponseWriter, r *http.Request) {
	if virtualDisplay() == "" {
		http.Error(w, "màn hình phụ đang tắt", http.StatusConflict)
		return
	}
	stopViewer() // a newer viewer replaces the old one
	stop := make(chan struct{})
	screen.Lock()
	screen.stop, screen.viewing = stop, true
	screen.Unlock()
	defer func() {
		screen.Lock()
		if screen.stop == stop {
			screen.stop = nil
			screen.viewing, screen.lastViewer = false, time.Now()
		}
		screen.Unlock()
	}()
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{}) // a stream outlives WriteTimeout; each flush sets its own
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	if err := stream(w, r, rc, stop); err != nil && !errors.Is(err, errViewerGone) {
		log.Printf("screen stream: %v", err)
	}
}

// writeStall bounds one flush; keep-alives arrive every 2 s, so a live phone never hits it.
const writeStall = 5 * time.Second

var errViewerGone = errors.New("viewer gone")

// stream runs on one locked OS thread: DXGI and Media Foundation objects stay on it.
func stream(w http.ResponseWriter, r *http.Request, rc *http.ResponseController, stop chan struct{}) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	procCoInitializeEx.Call(0, coinitMultithreaded)
	defer procCoUninitialize.Call()

	cap, err := openCapture()
	if err != nil {
		return err
	}
	defer func() {
		if cap != nil {
			cap.close()
		}
	}()
	enc, err := newEncoder(cap.w, cap.h, cap.w*cap.h*bitsPerPixel)
	if err != nil {
		return err
	}
	defer enc.close()
	out := bufio.NewWriterSize(w, 64<<10)
	flusher, _ := w.(http.Flusher)
	send := func(b []byte) error {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(b)))
		if _, err := out.Write(n[:]); err != nil {
			return errViewerGone
		}
		if _, err := out.Write(b); err != nil {
			return errViewerGone
		}
		return nil
	}
	flush := func() error {
		_ = rc.SetWriteDeadline(time.Now().Add(writeStall)) // a hung phone must not hold the capture
		if err := out.Flush(); err != nil {
			return errViewerGone
		}
		if flusher != nil {
			flusher.Flush()
		}
		return nil
	}
	var hdr [8]byte
	binary.BigEndian.PutUint32(hdr[:4], uint32(cap.w))
	binary.BigEndian.PutUint32(hdr[4:], uint32(cap.h))
	if _, err := out.Write(hdr[:]); err != nil || flush() != nil {
		return errViewerGone
	}

	// Fixed 30 fps clock: screen changes are collected while waiting for the next tick, and the
	// pointer is read at every tick, so it moves smoothly even when nothing else changes.
	tick, lastSent, dirty := time.Now(), time.Now(), true
	for {
		select {
		case <-stop:
			return nil
		case <-r.Context().Done():
			return errViewerGone
		default:
		}
		if wait := time.Until(tick); wait >= time.Millisecond {
			image, _, err := cap.next(uint32(wait / time.Millisecond))
			if errors.Is(err, errAccessLost) { // resolution change, lock screen, UAC…
				cap.close()
				c, err := reopenCapture(stop, r)
				if err != nil {
					cap = nil
					return err
				}
				cap = c
				if cap.w != enc.w || cap.h != enc.h {
					return nil // new size: the phone reconnects and reads the new header
				}
				dirty = true
				continue
			}
			if err != nil {
				return err
			}
			dirty = dirty || image
			continue
		}
		if tick = tick.Add(frameInterval); time.Until(tick) < 0 {
			tick = time.Now().Add(frameInterval) // fell behind: do not try to catch up
		}
		if cap.pollPointer() {
			dirty = true
		}
		if !dirty {
			if time.Since(lastSent) > keepAliveIdle {
				if send(nil) != nil || flush() != nil {
					return errViewerGone
				}
				lastSent = time.Now()
			}
			continue
		}
		if err := cap.read(func(pix []byte, pitch int) { toNV12(enc.nv12, pix, pitch, cap.w, cap.h) }); err != nil {
			return err
		}
		if cap.ptrVisible {
			drawPointer(enc.nv12, cap.w, cap.h, cap.ptrX, cap.ptrY)
		}
		if err := enc.encode(send); err != nil {
			return err
		}
		if err := flush(); err != nil {
			return err
		}
		lastSent, dirty = time.Now(), false
	}
}

func openCapture() (*capturer, error) {
	gdi := virtualDisplay()
	if gdi == "" {
		return nil, errors.New("màn hình phụ đang tắt")
	}
	return newCapturer(gdi)
}

func reopenCapture(stop chan struct{}, r *http.Request) (*capturer, error) {
	for {
		if c, err := openCapture(); err == nil {
			return c, nil
		} else if virtualDisplay() == "" {
			return nil, err
		}
		select {
		case <-stop:
			return nil, errViewerGone
		case <-r.Context().Done():
			return nil, errViewerGone
		case <-time.After(retryCapture):
		}
	}
}

// watchScreen removes a leftover virtual monitor at start and one nobody has watched for a while.
func watchScreen() {
	if virtualDisplay() != "" {
		if err := detachVirtual(); err != nil {
			log.Printf("screen cleanup: %v", err)
		}
	}
	for range time.Tick(time.Minute) {
		screen.Lock()
		idle := !screen.viewing && time.Since(screen.lastViewer) > idleDetach
		screen.Unlock()
		if idle && virtualDisplay() != "" {
			log.Printf("screen: no viewer for %v, detaching", idleDetach)
			if err := detachVirtual(); err != nil {
				log.Printf("screen idle detach: %v", err)
			}
		}
	}
}
