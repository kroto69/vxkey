package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"vxkey/internal/token"
)

type adminServer struct {
	srv  *http.Server
	lis  net.Listener
	path string
}

type revokeRequest struct {
	JTI string `json:"jti"`
	Exp int64  `json:"exp,omitempty"`
}

var jtiPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func startAdmin(path string, rev *token.Revocations) (*adminServer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	lis, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		lis.Close()
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/revoke", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var req revokeRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
			http.Error(w, "bad JSON body", http.StatusBadRequest)
			return
		}
		if !jtiPattern.MatchString(req.JTI) {
			http.Error(w, "bad jti", http.StatusBadRequest)
			return
		}
		if err := rev.Revoke(req.JTI, req.Exp); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"revoked": req.JTI})
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	a := &adminServer{srv: srv, lis: lis, path: path}
	go func() { _ = srv.Serve(lis) }()
	return a, nil
}

func (a *adminServer) Close() {
	if a == nil {
		return
	}
	_ = a.srv.Close()
	_ = a.lis.Close()
	_ = os.Remove(a.path)
}

// Revoke asks a running gateway to revoke a token over its Unix socket.
func Revoke(sock, jti string) error {
	if !jtiPattern.MatchString(jti) {
		return errors.New("bad jti")
	}
	body, err := json.Marshal(revokeRequest{JTI: jti})
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sock)
			},
		},
	}
	resp, err := client.Post("http://vxkey/revoke", "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("admin socket: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("revoke refused: %s", bytes.TrimSpace(b))
	}
	return nil
}
