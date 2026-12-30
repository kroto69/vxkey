// Package proxy implements the vxkey gRPC gateway.
package proxy

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"vxkey/internal/audit"
	"vxkey/internal/token"
)

type Config struct {
	// Upstream is the virtax control API target, with or without a scheme.
	Upstream string
	// UpstreamKey is the real cluster API key. It never leaves the gateway.
	UpstreamKey string
	// UpstreamCA is an optional PEM bundle for an https upstream.
	UpstreamCA string
	// PubKey verifies incoming vxkey tokens.
	PubKey ed25519.PublicKey
	// Revocations is the live revocation list.
	Revocations *token.Revocations
	// Audit receives one line per decision.
	Audit *audit.Logger
	// TLSCert and TLSKey terminate TLS for clients when both are set.
	TLSCert string
	TLSKey  string
	// AdminSock enables live revocation over a local Unix socket.
	AdminSock string
}

type Server struct {
	cfg   Config
	conn  *grpc.ClientConn
	grpc  *grpc.Server
	admin *adminServer
}

// NewServer prepares the upstream connection. Serve starts listening.
func NewServer(cfg Config) (*Server, error) {
	if cfg.UpstreamKey == "" {
		return nil, errors.New("upstream API key is required")
	}
	if len(cfg.PubKey) != ed25519.PublicKeySize {
		return nil, errors.New("a valid ed25519 public key is required")
	}
	if cfg.Revocations == nil {
		return nil, errors.New("revocation list is required")
	}
	creds, target, err := upstreamCredentials(cfg.Upstream, cfg.UpstreamCA)
	if err != nil {
		return nil, err
	}
	conn, err := grpc.NewClient(target,
		grpc.WithTransportCredentials(creds),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(64<<20), grpc.MaxCallSendMsgSize(64<<20)),
	)
	if err != nil {
		return nil, fmt.Errorf("dial upstream: %w", err)
	}
	return &Server{cfg: cfg, conn: conn}, nil
}

func (s *Server) Serve(lis net.Listener) error {
	opts := []grpc.ServerOption{
		grpc.ForceServerCodec(rawCodec{}),
		grpc.UnknownServiceHandler(s.handle),
		grpc.MaxRecvMsgSize(64 << 20),
		grpc.MaxSendMsgSize(64 << 20),
	}
	if (s.cfg.TLSCert == "") != (s.cfg.TLSKey == "") {
		return errors.New("both --tls-cert and --tls-key are required to serve TLS")
	}
	if s.cfg.TLSCert != "" {
		creds, err := credentials.NewServerTLSFromFile(s.cfg.TLSCert, s.cfg.TLSKey)
		if err != nil {
			return fmt.Errorf("load serving TLS: %w", err)
		}
		opts = append(opts, grpc.Creds(creds))
	}
	if s.cfg.AdminSock != "" {
		a, err := startAdmin(s.cfg.AdminSock, s.cfg.Revocations)
		if err != nil {
			return fmt.Errorf("start admin socket: %w", err)
		}
		s.admin = a
	}
	s.grpc = grpc.NewServer(opts...)
	return s.grpc.Serve(lis)
}

// Stop closes the admin socket and gracefully stops gRPC.
func (s *Server) Stop() {
	if s.admin != nil {
		s.admin.Close()
	}
	if s.grpc != nil {
		s.grpc.GracefulStop()
	}
	if s.conn != nil {
		_ = s.conn.Close()
	}
}

func (s *Server) handle(_ any, stream grpc.ServerStream) error {
	method, ok := grpc.MethodFromServerStream(stream)
	if !ok {
		return status.Error(codes.Internal, "no method in stream")
	}
	raw, err := bearerToken(stream.Context())
	if err != nil {
		s.log("", "", method, "", "deny", "unauthenticated")
		return status.Error(codes.Unauthenticated, err.Error())
	}
	claims, err := token.Parse(raw, s.cfg.PubKey)
	if err != nil {
		s.log("", "", method, "", "deny", "invalid_token")
		return status.Error(codes.Unauthenticated, "invalid token")
	}
	if s.cfg.Revocations.IsRevoked(claims.JTI) {
		s.log(claims.JTI, claims.Sub, method, "", "deny", "revoked")
		return status.Error(codes.PermissionDenied, "token revoked")
	}
	pol := FromClaims(claims)
	if !pol.AllowsMethod(method) {
		s.log(claims.JTI, claims.Sub, method, "", "deny", "method_not_allowed")
		return status.Error(codes.PermissionDenied, "method_not_allowed")
	}

	first := &rawMessage{}
	if err := stream.RecvMsg(first); err != nil {
		s.log(claims.JTI, claims.Sub, method, "", "deny", "no_first_message")
		return status.Error(codes.InvalidArgument, "cannot read first request message")
	}
	d := pol.Check(method, first.b)
	decision := "deny"
	if d.Allowed {
		decision = "allow"
	}
	s.log(claims.JTI, claims.Sub, method, d.Target, decision, d.Reason)
	if !d.Allowed {
		return status.Error(codes.PermissionDenied, d.Reason)
	}

	ctx, cancel := context.WithCancel(stream.Context())
	defer cancel()
	out, err := outgoingMetadata(stream.Context(), s.cfg.UpstreamKey)
	if err != nil {
		return status.Error(codes.Internal, "cannot prepare upstream metadata")
	}
	cs, err := s.conn.NewStream(metadata.NewOutgoingContext(ctx, out),
		&grpc.StreamDesc{StreamName: method, ClientStreams: true, ServerStreams: true},
		method, grpc.ForceCodec(rawCodec{}))
	if err != nil {
		return asStatus(err)
	}
	if err := cs.SendMsg(first); err != nil {
		return asStatus(err)
	}

	clientDone := make(chan struct{})
	go func() {
		defer close(clientDone)
		for {
			m := &rawMessage{}
			if err := stream.RecvMsg(m); err != nil {
				if errors.Is(err, io.EOF) {
					_ = cs.CloseSend()
				}
				return
			}
			if err := cs.SendMsg(m); err != nil {
				return
			}
		}
	}()

	if hdr, err := cs.Header(); err == nil && len(hdr) > 0 {
		_ = stream.SendHeader(hdr)
	}
	for {
		m := &rawMessage{}
		err := cs.RecvMsg(m)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if tr := cs.Trailer(); len(tr) > 0 {
				stream.SetTrailer(tr)
			}
			return asStatus(err)
		}
		if err := stream.SendMsg(m); err != nil {
			return asStatus(err)
		}
	}
	if tr := cs.Trailer(); len(tr) > 0 {
		stream.SetTrailer(tr)
	}
	return nil
}

func (s *Server) log(jti, sub, method, target, decision, reason string) {
	if s.cfg.Audit == nil {
		return
	}
	_ = s.cfg.Audit.Log(audit.Entry{
		JTI: jti, Sub: sub, Method: method, Target: target,
		Decision: decision, Reason: reason,
	})
}

func bearerToken(ctx context.Context) (string, error) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return "", errors.New("missing authorization metadata")
	}
	values := md.Get("authorization")
	if len(values) != 1 {
		return "", errors.New("exactly one authorization header is required")
	}
	raw, ok := strings.CutPrefix(values[0], "Bearer ")
	if !ok || raw == "" || strings.ContainsAny(raw, " \t\r\n") {
		return "", errors.New("authorization must be Bearer <token>")
	}
	return raw, nil
}

func outgoingMetadata(ctx context.Context, upstreamKey string) (metadata.MD, error) {
	in, _ := metadata.FromIncomingContext(ctx)
	out := metadata.MD{}
	for k, vs := range in {
		if skipMetadata(k) {
			continue
		}
		out[k] = append([]string(nil), vs...)
	}
	if upstreamKey == "" {
		return nil, errors.New("empty upstream key")
	}
	out.Set("authorization", "Bearer "+upstreamKey)
	return out, nil
}

func skipMetadata(k string) bool {
	if strings.HasPrefix(k, ":") || strings.HasPrefix(k, "grpc-") {
		return true
	}
	switch k {
	case "authorization", "content-type", "te", "user-agent":
		return true
	}
	return false
}

func upstreamCredentials(raw, caFile string) (credentials.TransportCredentials, string, error) {
	target := raw
	secure := false
	serverName := ""
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return nil, "", fmt.Errorf("bad upstream URL: %w", err)
		}
		switch u.Scheme {
		case "https", "grpcs":
			secure = true
		case "http", "grpc":
		default:
			return nil, "", fmt.Errorf("unsupported upstream scheme %q", u.Scheme)
		}
		target = u.Host
		serverName = u.Hostname()
		if target == "" {
			return nil, "", errors.New("upstream URL has no host")
		}
	}
	if !secure {
		return insecure.NewCredentials(), target, nil
	}
	tlsCfg := &tls.Config{ServerName: serverName, MinVersion: tls.VersionTLS12}
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, "", fmt.Errorf("read upstream CA: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, "", errors.New("upstream CA contains no certificates")
		}
		tlsCfg.RootCAs = pool
	}
	return credentials.NewTLS(tlsCfg), target, nil
}

func asStatus(err error) error {
	if err == nil {
		return nil
	}
	if s, ok := status.FromError(err); ok {
		return s.Err()
	}
	if errors.Is(err, context.Canceled) {
		return status.Error(codes.Canceled, "canceled")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return status.Error(codes.DeadlineExceeded, "deadline exceeded")
	}
	return status.Error(codes.Internal, err.Error())
}

// rawMessage carries one already-encoded protobuf frame through the proxy.
type rawMessage struct{ b []byte }

type rawCodec struct{}

func (rawCodec) Marshal(v any) ([]byte, error) {
	switch m := v.(type) {
	case *rawMessage:
		return m.b, nil
	case rawMessage:
		return m.b, nil
	case []byte:
		return m, nil
	default:
		return nil, fmt.Errorf("rawCodec: unsupported type %T", v)
	}
}

func (rawCodec) Unmarshal(data []byte, v any) error {
	m, ok := v.(*rawMessage)
	if !ok {
		return fmt.Errorf("rawCodec: want *rawMessage, got %T", v)
	}
	m.b = append(m.b[:0], data...)
	return nil
}

func (rawCodec) Name() string { return "proto" }
