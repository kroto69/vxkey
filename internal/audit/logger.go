// Package audit writes one JSON decision per line.
package audit

import (
	"encoding/json"
	"os"
	"sync"
	"time"
)

type Entry struct {
	TS       string `json:"ts"`
	JTI      string `json:"jti,omitempty"`
	Sub      string `json:"sub,omitempty"`
	Method   string `json:"method"`
	Target   string `json:"target,omitempty"`
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
}

type Logger struct {
	mu sync.Mutex
	f  *os.File
}

// Open opens path for appending, creating it with 0600 if needed. An empty
// path returns a logger that discards entries.
func Open(path string) (*Logger, error) {
	if path == "" {
		return &Logger{}, nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	return &Logger{f: f}, nil
}

func (l *Logger) Log(e Entry) error {
	if l == nil || l.f == nil {
		return nil
	}
	if e.TS == "" {
		e.TS = time.Now().UTC().Format(time.RFC3339Nano)
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	l.mu.Lock()
	defer l.mu.Unlock()
	_, err = l.f.Write(b)
	return err
}

func (l *Logger) Close() error {
	if l == nil || l.f == nil {
		return nil
	}
	return l.f.Close()
}
