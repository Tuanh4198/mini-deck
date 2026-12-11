package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const (
	maxClockSkew = 30 * time.Second
	nonceTTL     = 2 * maxClockSkew
)

// isLocal is true for requests arriving over USB (adb reverse lands on 127.0.0.1).
func isLocal(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	return err == nil && net.ParseIP(host).IsLoopback()
}

// fromApp tells the deck app (over adb reverse) from a web page in a local browser: browsers send
// Origin / Sec-Fetch-Site on cross-site requests, and DNS rebinding shows up as a foreign Host.
func fromApp(r *http.Request) bool {
	if r.Header.Get("Origin") != "" {
		return false
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "none", "same-origin":
	default:
		return false
	}
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	return host == "127.0.0.1" || host == "localhost"
}

// tailnet is Tailscale's CGNAT range; its peers are as trusted as the LAN (requests are still signed).
var tailnet = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

func isPrivateIP(ip net.IP) bool {
	return ip != nil && (ip.IsPrivate() || ip.IsLoopback() || tailnet.Contains(ip))
}

func isPrivate(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	return err == nil && isPrivateIP(net.ParseIP(host))
}

// privateOnly serves LAN/Tailscale/USB callers without a signature (harmless data only, e.g. /time).
func privateOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isPrivate(r) {
			dropSilently(w)
			return
		}
		next(w, r)
	}
}

// signature = hex(HMAC-SHA256(key, METHOD \n PATH \n TS \n NONCE)); the phone computes the same.
func signature(keyHex, method, path, ts, nonce string) string {
	key, _ := hex.DecodeString(keyHex)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(method + "\n" + path + "\n" + ts + "\n" + nonce))
	return hex.EncodeToString(mac.Sum(nil))
}

type nonceCache struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

// fresh records the nonce and reports whether it was unused (blocks replayed requests).
func (c *nonceCache) fresh(nonce string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for n, t := range c.seen {
		if now.Sub(t) > nonceTTL {
			delete(c.seen, n)
		}
	}
	if _, used := c.seen[nonce]; used {
		return false
	}
	c.seen[nonce] = now
	return true
}

// verified checks a Wi-Fi request: known phone, valid signature, recent timestamp, unused nonce.
func verified(r *http.Request, s *store, nonces *nonceCache) bool {
	phoneID := r.Header.Get("X-Deck-Phone")
	ts := r.Header.Get("X-Deck-Ts")
	nonce := r.Header.Get("X-Deck-Nonce")
	sig := r.Header.Get("X-Deck-Sig")
	if phoneID == "" || ts == "" || len(nonce) < 16 || sig == "" {
		return false
	}
	key, ok := s.keyFor(phoneID)
	if !ok {
		return false
	}
	ms, err := strconv.ParseInt(ts, 10, 64)
	now := time.Now()
	if err != nil || now.Sub(time.UnixMilli(ms)).Abs() > maxClockSkew {
		return false
	}
	want := signature(key, r.Method, r.URL.Path, ts, nonce)
	if !hmac.Equal([]byte(want), []byte(sig)) {
		return false
	}
	return nonces.fresh(phoneID+":"+nonce, now)
}

// dropSilently closes the connection without any reply, so strangers learn nothing.
func dropSilently(w http.ResponseWriter) {
	if hj, ok := w.(http.Hijacker); ok {
		if conn, _, err := hj.Hijack(); err == nil {
			_ = conn.Close()
			return
		}
	}
	w.WriteHeader(http.StatusNotFound)
}

// guard lets USB requests through, and Wi-Fi requests only when signed by a paired phone.
func guard(s *store, nonces *nonceCache, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if isLocal(r) {
			if !fromApp(r) {
				dropSilently(w)
				return
			}
			next(w, r)
			return
		}
		if !isPrivate(r) || !verified(r, s, nonces) {
			dropSilently(w)
			return
		}
		next(w, r)
	}
}

// usbOnly is for pairing: the key is handed out over the cable, never over Wi-Fi.
func usbOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isLocal(r) || !fromApp(r) {
			dropSilently(w)
			return
		}
		next(w, r)
	}
}
