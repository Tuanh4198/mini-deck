package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// identity is this PC's permanent deck identity, created on first run.
type identity struct {
	PCID string `json:"pcId"`
	Name string `json:"name"`
}

// pairedPhone is one phone allowed to send commands; the key never travels over Wi-Fi.
type pairedPhone struct {
	PhoneID  string    `json:"phoneId"`
	Name     string    `json:"name"`
	Key      string    `json:"key"` // hex, 32 random bytes
	PairedAt time.Time `json:"pairedAt"`
}

type store struct {
	dir    string
	mu     sync.RWMutex
	self   identity
	phones []pairedPhone
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// writeJSON writes atomically so a crash never leaves a half-written pairing file.
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func openStore(dir string) (*store, error) {
	s := &store{dir: dir}
	idPath := filepath.Join(dir, "identity.json")
	if err := readJSON(idPath, &s.self); errors.Is(err, os.ErrNotExist) {
		id, err := randomHex(16)
		if err != nil {
			return nil, err
		}
		host, _ := os.Hostname()
		s.self = identity{PCID: id, Name: host}
		if err := writeJSON(idPath, s.self); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if err := readJSON(filepath.Join(dir, "paired.json"), &s.phones); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

// pair adds the phone, or gives it a fresh key if it was paired before; other phones are kept.
func (s *store) pair(phoneID, name string) (string, error) {
	key, err := randomHex(32)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := pairedPhone{PhoneID: phoneID, Name: name, Key: key, PairedAt: time.Now()}
	next := make([]pairedPhone, 0, len(s.phones)+1)
	for _, p := range s.phones {
		if p.PhoneID != phoneID {
			next = append(next, p)
		}
	}
	next = append(next, entry)
	if err := writeJSON(filepath.Join(s.dir, "paired.json"), next); err != nil {
		return "", err
	}
	s.phones = next
	return key, nil
}

func (s *store) keyFor(phoneID string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.phones {
		if p.PhoneID == phoneID {
			return p.Key, true
		}
	}
	return "", false
}
