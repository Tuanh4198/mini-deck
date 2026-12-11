package main

import (
	"errors"
	"sync"
	"syscall"
	"unsafe"
)

// H.264 encoding with Windows' own Media Foundation encoder (no extra software installed).
// Baseline profile, low-latency mode, Annex-B output that Android's MediaCodec decodes directly.

var (
	mfplat                   = syscall.NewLazyDLL("mfplat.dll")
	procMFStartup            = mfplat.NewProc("MFStartup")
	procMFCreateMediaType    = mfplat.NewProc("MFCreateMediaType")
	procMFCreateSample       = mfplat.NewProc("MFCreateSample")
	procMFCreateMemoryBuffer = mfplat.NewProc("MFCreateMemoryBuffer")
	procCoCreateInstance     = ole32.NewProc("CoCreateInstance")
	mfOnce                   sync.Once
	mfErr                    error
	clsidMSH264Encoder       = guid(0x6ca50344, 0x051a, 0x4ded, 0x97, 0x79, 0xa4, 0x33, 0x05, 0x16, 0x5e, 0x35)
	iidIMFTransform          = guid(0xbf94c121, 0x5b05, 0x4e6f, 0x80, 0x00, 0xba, 0x59, 0x89, 0x61, 0x41, 0x4d)
	mfMTMajorType            = guid(0x48eba18e, 0xf8c9, 0x4687, 0xbf, 0x11, 0x0a, 0x74, 0xc9, 0xf9, 0x6a, 0x8f)
	mfMTSubtype              = guid(0xf7e34c9a, 0x42e8, 0x4714, 0xb7, 0x4b, 0xcb, 0x29, 0xd7, 0x2c, 0x35, 0xe5)
	mfMTFrameSize            = guid(0x1652c33d, 0xd6b2, 0x4012, 0xb8, 0x34, 0x72, 0x03, 0x08, 0x49, 0xa3, 0x7d)
	mfMTFrameRate            = guid(0xc459a2e8, 0x3d2c, 0x4e44, 0xb1, 0x32, 0xfe, 0xe5, 0x15, 0x6c, 0x7b, 0xb0)
	mfMTAvgBitrate           = guid(0x20332624, 0xfb0d, 0x4d9e, 0xbd, 0x0d, 0xcb, 0xf6, 0x78, 0x6c, 0x10, 0x2e)
	mfMTInterlaceMode        = guid(0xe2724bb8, 0xe676, 0x4806, 0xb4, 0xb2, 0xa8, 0xd6, 0xef, 0xb4, 0x4c, 0xcd)
	mfMTMpeg2Profile         = guid(0xad76a80b, 0x2d5c, 0x4e0b, 0xb3, 0x75, 0x64, 0xe5, 0x20, 0x13, 0x70, 0x36)
	mfMTPixelAspect          = guid(0xc6376a1e, 0x8d0a, 0x4027, 0xbe, 0x45, 0x6d, 0x9a, 0x0a, 0xd3, 0x9b, 0xb6)
	mfLowLatency             = guid(0x9c27891a, 0xed7a, 0x40e1, 0x88, 0xe8, 0xb2, 0x27, 0x27, 0xa0, 0x24, 0xee)
	mfMediaTypeVideo         = guid(0x73646976, 0x0000, 0x0010, 0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71)
	mfVideoFormatH264        = guid(0x34363248, 0x0000, 0x0010, 0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71)
	mfVideoFormatNV12        = guid(0x3231564e, 0x0000, 0x0010, 0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71)
	errEncoderNeedsRestart   = errors.New("encoder output type changed")
)

const (
	mfVersion             = 0x00020070
	coinitMultithreaded   = 0x0
	clsctxInprocServer    = 0x1
	vtGetOutputStreamInfo = 7 // IMFTransform
	vtGetAttributes       = 8
	vtSetInputType        = 15
	vtSetOutputType       = 16
	vtProcessMessage      = 23
	vtProcessInput        = 24
	vtProcessOutput       = 25
	vtSetUINT32           = 21 // IMFAttributes / IMFMediaType / IMFSample
	vtSetUINT64           = 22
	vtSetGUID             = 24
	vtSetSampleTime       = 36 // IMFSample
	vtSetSampleDuration   = 38
	vtContiguousBuffer    = 41
	vtAddBuffer           = 42
	vtBufLock             = 3 // IMFMediaBuffer
	vtBufUnlock           = 4
	vtBufGetCurrentLength = 5
	vtBufSetCurrentLength = 6
	msgBeginStreaming     = 0x10000000
	msgStartOfStream      = 0x10000003
	streamProvidesSamples = 0x100
	hrNeedMoreInput       = 0xC00D6D72
	hrStreamChange        = 0xC00D6D61
	frameDuration100ns    = 333333 // 30 fps
	interlaceProgressive  = 2
	profileBaseline       = 66
)

func guid(d1 uint32, d2, d3 uint16, b ...byte) syscall.GUID {
	g := syscall.GUID{Data1: d1, Data2: d2, Data3: d3}
	copy(g.Data4[:], b)
	return g
}

type encoder struct {
	mft        uintptr
	w, h       int
	outSize    uint32
	mftSamples bool
	pts        int64
	nv12       []byte
	// Reused across frames when we provide the output sample (software MFT): one sample + buffer
	// and one Go slice, instead of fresh 1 MB allocations twice per frame.
	outSample, outBuf uintptr
	au                []byte
}

type outputDataBuffer struct {
	StreamID uint32
	Sample   uintptr
	Status   uint32
	Events   uintptr
}

// newEncoder must be called on the COM-initialised thread that will use it.
func newEncoder(w, h, bitrate int) (*encoder, error) {
	mfOnce.Do(func() {
		if rc, _, _ := procMFStartup.Call(mfVersion, 0); rc != 0 {
			mfErr = syscall.Errno(rc)
		}
	})
	if mfErr != nil {
		return nil, mfErr
	}
	e := &encoder{w: w, h: h, nv12: make([]byte, w*h*3/2)}
	if rc, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidMSH264Encoder)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIMFTransform)), uintptr(unsafe.Pointer(&e.mft))); rc != 0 {
		return nil, syscall.Errno(rc)
	}
	var attrs uintptr
	if comCall(e.mft, vtGetAttributes, uintptr(unsafe.Pointer(&attrs))) == 0 && attrs != 0 {
		comCall(attrs, vtSetUINT32, uintptr(unsafe.Pointer(&mfLowLatency)), 1)
		comCall(attrs, vtRelease)
	}
	size := uintptr(uint64(w)<<32 | uint64(h))
	rate := uintptr(uint64(30)<<32 | 1)
	aspect := uintptr(uint64(1)<<32 | 1)
	out, err := mediaType(&mfVideoFormatH264, size, rate, aspect)
	if err != nil {
		e.close()
		return nil, err
	}
	comCall(out, vtSetUINT32, uintptr(unsafe.Pointer(&mfMTAvgBitrate)), uintptr(bitrate))
	comCall(out, vtSetUINT32, uintptr(unsafe.Pointer(&mfMTMpeg2Profile)), profileBaseline)
	rc := comCall(e.mft, vtSetOutputType, 0, out, 0)
	comCall(out, vtRelease)
	if rc != 0 {
		e.close()
		return nil, syscall.Errno(rc)
	}
	in, err := mediaType(&mfVideoFormatNV12, size, rate, aspect)
	if err != nil {
		e.close()
		return nil, err
	}
	rc = comCall(e.mft, vtSetInputType, 0, in, 0)
	comCall(in, vtRelease)
	if rc != 0 {
		e.close()
		return nil, syscall.Errno(rc)
	}
	var info struct{ Flags, Size, Align uint32 }
	comCall(e.mft, vtGetOutputStreamInfo, 0, uintptr(unsafe.Pointer(&info)))
	e.outSize, e.mftSamples = info.Size, info.Flags&streamProvidesSamples != 0
	if e.outSize < uint32(w*h) {
		e.outSize = uint32(w * h)
	}
	comCall(e.mft, vtProcessMessage, msgBeginStreaming, 0)
	comCall(e.mft, vtProcessMessage, msgStartOfStream, 0)
	return e, nil
}

func mediaType(subtype *syscall.GUID, size, rate, aspect uintptr) (uintptr, error) {
	var mt uintptr
	if rc, _, _ := procMFCreateMediaType.Call(uintptr(unsafe.Pointer(&mt))); rc != 0 {
		return 0, syscall.Errno(rc)
	}
	comCall(mt, vtSetGUID, uintptr(unsafe.Pointer(&mfMTMajorType)), uintptr(unsafe.Pointer(&mfMediaTypeVideo)))
	comCall(mt, vtSetGUID, uintptr(unsafe.Pointer(&mfMTSubtype)), uintptr(unsafe.Pointer(subtype)))
	comCall(mt, vtSetUINT64, uintptr(unsafe.Pointer(&mfMTFrameSize)), size)
	comCall(mt, vtSetUINT64, uintptr(unsafe.Pointer(&mfMTFrameRate)), rate)
	comCall(mt, vtSetUINT64, uintptr(unsafe.Pointer(&mfMTPixelAspect)), aspect)
	comCall(mt, vtSetUINT32, uintptr(unsafe.Pointer(&mfMTInterlaceMode)), interlaceProgressive)
	return mt, nil
}

// encode feeds e.nv12 (already filled) and returns the H.264 access units that came out.
func (e *encoder) encode(emit func([]byte) error) error {
	var buf, sample uintptr
	if rc, _, _ := procMFCreateMemoryBuffer.Call(uintptr(len(e.nv12)), uintptr(unsafe.Pointer(&buf))); rc != 0 {
		return syscall.Errno(rc)
	}
	defer comCall(buf, vtRelease)
	var p uintptr
	comCall(buf, vtBufLock, uintptr(unsafe.Pointer(&p)), 0, 0)
	if p == 0 {
		return errors.New("không cấp được bộ đệm khung hình")
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(p)), len(e.nv12)), e.nv12) //nolint:govet // MF-owned memory
	comCall(buf, vtBufUnlock)
	comCall(buf, vtBufSetCurrentLength, uintptr(len(e.nv12)))
	if rc, _, _ := procMFCreateSample.Call(uintptr(unsafe.Pointer(&sample))); rc != 0 {
		return syscall.Errno(rc)
	}
	defer comCall(sample, vtRelease)
	comCall(sample, vtAddBuffer, buf)
	comCall(sample, vtSetSampleTime, uintptr(e.pts))
	comCall(sample, vtSetSampleDuration, frameDuration100ns)
	e.pts += frameDuration100ns
	if rc := uint32(comCall(e.mft, vtProcessInput, 0, sample, 0)); rc != 0 {
		return syscall.Errno(rc)
	}
	for {
		au, err := e.pull()
		if err != nil || au == nil {
			return err
		}
		if err := emit(au); err != nil {
			return err
		}
	}
}

// pull takes one encoded access unit out of the encoder; nil when it wants more input.
func (e *encoder) pull() ([]byte, error) {
	var data outputDataBuffer
	if !e.mftSamples {
		if e.outSample == 0 {
			if rc, _, _ := procMFCreateMemoryBuffer.Call(uintptr(e.outSize), uintptr(unsafe.Pointer(&e.outBuf))); rc != 0 {
				return nil, syscall.Errno(rc)
			}
			if rc, _, _ := procMFCreateSample.Call(uintptr(unsafe.Pointer(&e.outSample))); rc != 0 {
				return nil, syscall.Errno(rc)
			}
			comCall(e.outSample, vtAddBuffer, e.outBuf)
		}
		comCall(e.outBuf, vtBufSetCurrentLength, 0)
		data.Sample = e.outSample
	}
	var status uint32
	rc := uint32(comCall(e.mft, vtProcessOutput, 0, 1, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&status))))
	if data.Events != 0 {
		comCall(data.Events, vtRelease)
	}
	defer func() {
		if data.Sample != 0 && data.Sample != e.outSample { // MFT-allocated: ours to release
			comCall(data.Sample, vtRelease)
		}
	}()
	switch rc {
	case 0:
	case hrNeedMoreInput:
		return nil, nil
	case hrStreamChange:
		return nil, errEncoderNeedsRestart
	default:
		return nil, syscall.Errno(rc)
	}
	var cb uintptr
	if comCall(data.Sample, vtContiguousBuffer, uintptr(unsafe.Pointer(&cb))) != 0 {
		return nil, errors.New("không đọc được dữ liệu nén")
	}
	defer comCall(cb, vtRelease)
	var p uintptr
	var n uint32
	comCall(cb, vtBufLock, uintptr(unsafe.Pointer(&p)), 0, uintptr(unsafe.Pointer(&n)))
	if p == 0 {
		return nil, errors.New("không đọc được dữ liệu nén")
	}
	if cap(e.au) < int(n) {
		e.au = make([]byte, n)
	}
	out := e.au[:n]                                        // valid until the next pull: emit writes it out before that
	copy(out, unsafe.Slice((*byte)(unsafe.Pointer(p)), n)) //nolint:govet // MF-owned memory
	comCall(cb, vtBufUnlock)
	return out, nil
}

func (e *encoder) close() {
	for _, p := range []*uintptr{&e.outSample, &e.outBuf} {
		if *p != 0 {
			comCall(*p, vtRelease)
			*p = 0
		}
	}
	if e.mft != 0 {
		comCall(e.mft, vtRelease)
		e.mft = 0
	}
}
