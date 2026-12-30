package proxy

import (
	"context"
	"crypto/ed25519"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"vxkey/internal/audit"
	"vxkey/internal/token"
)

func claimsForTest(methods ...string) token.Claims {
	now := time.Now()
	return token.Claims{
		JTI:     "tok_test",
		Sub:     "tester",
		Iat:     now.Unix(),
		Exp:     now.Add(time.Minute).Unix(),
		Methods: methods,
		Objects: map[string][]string{
			"machine": {"mch_a"},
		},
	}
}

type fakeUpstream struct {
	mu    sync.Mutex
	auth  map[string][]string
	calls map[string]int
}

func newFakeUpstream(t *testing.T) (string, *fakeUpstream) {
	t.Helper()
	f := &fakeUpstream{auth: map[string][]string{}, calls: map[string]int{}}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer(
		grpc.ForceServerCodec(rawCodec{}),
		grpc.UnknownServiceHandler(f.handle),
	)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	return lis.Addr().String(), f
}

func (f *fakeUpstream) handle(_ any, stream grpc.ServerStream) error {
	method, _ := grpc.MethodFromServerStream(stream)
	md, _ := metadata.FromIncomingContext(stream.Context())
	f.mu.Lock()
	f.auth[method] = append([]string(nil), md.Get("authorization")...)
	f.calls[method]++
	f.mu.Unlock()

	first := &rawMessage{}
	if err := stream.RecvMsg(first); err != nil {
		return err
	}
	_, target, _, _ := Extract(method, first.b)
	if method == MethodMachineGet && target == "mch_err" {
		return status.Error(codes.NotFound, "no such machine")
	}
	if err := stream.SendHeader(metadata.Pairs("x-upstream", "yes")); err != nil {
		return err
	}
	stream.SetTrailer(metadata.Pairs("x-trailer", "done"))
	if method == MethodInsideExec {
		for {
			m := &rawMessage{}
			err := stream.RecvMsg(m)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return err
			}
		}
		_ = stream.SendMsg(&rawMessage{b: []byte("chunk-1")})
		_ = stream.SendMsg(&rawMessage{b: []byte("chunk-2")})
		return nil
	}
	return stream.SendMsg(&rawMessage{b: []byte("ok:" + target)})
}

func startGateway(t *testing.T, upstream string, pub ed25519.PublicKey, rev *token.Revocations, auditPath string) string {
	t.Helper()
	auditLog, err := audit.Open(auditPath)
	if err != nil {
		t.Fatal(err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gw, err := NewServer(Config{
		Upstream: upstream, UpstreamKey: "ROOTKEY", PubKey: pub,
		Revocations: rev, Audit: auditLog,
	})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = gw.Serve(lis) }()
	t.Cleanup(func() {
		gw.Stop()
		_ = auditLog.Close()
	})
	return lis.Addr().String()
}

func dial(t *testing.T, addr string) *grpc.ClientConn {
	t.Helper()
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(rawCodec{})),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func invoke(ctx context.Context, conn *grpc.ClientConn, method string, req []byte) ([]byte, metadata.MD, metadata.MD, error) {
	var resp rawMessage
	var hdr, tr metadata.MD
	err := conn.Invoke(ctx, method, &rawMessage{b: req}, &resp, grpc.Header(&hdr), grpc.Trailer(&tr))
	return resp.b, hdr, tr, err
}

func TestGatewayEndToEnd(t *testing.T) {
	pub, priv, err := token.GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	key, _ := token.DecodePrivateKey(token.EncodeKey(priv))
	pk, _ := token.DecodePublicKey(token.EncodeKey(pub))
	upstream, fake := newFakeUpstream(t)
	rev, _ := token.OpenRevocations("")
	auditPath := filepath.Join(t.TempDir(), "audit.jsonl")
	gwAddr := startGateway(t, upstream, pk, rev, auditPath)
	conn := dial(t, gwAddr)

	claims := claimsForTest(MethodMachineGet, MethodInsideExec, MethodSecretGet)
	tok, err := token.Sign(claims, key)
	if err != nil {
		t.Fatal(err)
	}
	bearer := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+tok)

	// Allowed unary call, with upstream header and trailer propagation.
	body, hdr, tr, err := invoke(bearer, conn, MethodMachineGet, pbStr(1, "mch_a"))
	if err != nil {
		t.Fatalf("allowed get: %v", err)
	}
	if string(body) != "ok:mch_a" {
		t.Fatalf("response %q", body)
	}
	if hdr.Get("x-upstream")[0] != "yes" || tr.Get("x-trailer")[0] != "done" {
		t.Fatalf("headers/trailers not propagated: hdr=%v tr=%v", hdr, tr)
	}
	fake.mu.Lock()
	if got := fake.auth[MethodMachineGet]; len(got) != 1 || got[0] != "Bearer ROOTKEY" {
		t.Fatalf("upstream auth = %v, want the root key only", got)
	}
	fake.mu.Unlock()

	// Same method, object outside the token.
	_, _, _, err = invoke(bearer, conn, MethodMachineGet, pbStr(1, "mch_b"))
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("machine b: %v", err)
	}
	// Method not in the allowlist.
	_, _, _, err = invoke(bearer, conn, MethodMachineRemove, pbStr(1, "mch_a"))
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("remove: %v", err)
	}
	_, _, _, err = invoke(bearer, conn, MethodDiskCopy, pbStr(1, "dsk_a"))
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("disk copy: %v", err)
	}
	// Secret/Get is allowlisted, but objects.secret is empty.
	secretReq := pbMsg(1, append(pbStr(1, "prod"), pbStr(2, "db")...))
	_, _, _, err = invoke(bearer, conn, MethodSecretGet, secretReq)
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("secret get: %v", err)
	}
	// Upstream errors keep their code.
	errClaims := claimsForTest(MethodMachineGet)
	errClaims.Objects["machine"] = []string{"mch_err"}
	errTok, _ := token.Sign(errClaims, key)
	errCtx := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+errTok)
	_, _, _, err = invoke(errCtx, conn, MethodMachineGet, pbStr(1, "mch_err"))
	if status.Code(err) != codes.NotFound {
		t.Fatalf("upstream status not propagated: %v", err)
	}

	// Bidirectional streaming exec.
	stream, err := conn.NewStream(bearer,
		&grpc.StreamDesc{StreamName: MethodInsideExec, ClientStreams: true, ServerStreams: true},
		MethodInsideExec)
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.SendMsg(&rawMessage{b: pbMsg(1, pbStr(1, "mch_a"))}); err != nil {
		t.Fatal(err)
	}
	if err := stream.SendMsg(&rawMessage{b: []byte("stdin")}); err != nil {
		t.Fatal(err)
	}
	if err := stream.CloseSend(); err != nil {
		t.Fatal(err)
	}
	var chunks []string
	for {
		m := &rawMessage{}
		err := stream.RecvMsg(m)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("exec stream: %v", err)
		}
		chunks = append(chunks, string(m.b))
	}
	if len(chunks) != 2 || chunks[0] != "chunk-1" || chunks[1] != "chunk-2" {
		t.Fatalf("chunks = %v", chunks)
	}

	// Revocation takes effect immediately.
	if err := rev.Revoke(claims.JTI, 0); err != nil {
		t.Fatal(err)
	}
	_, _, _, err = invoke(bearer, conn, MethodMachineGet, pbStr(1, "mch_a"))
	if status.Code(err) != codes.PermissionDenied || !strings.Contains(err.Error(), "revoked") {
		t.Fatalf("revoked token: %v", err)
	}

	// Missing and invalid tokens are unauthenticated.
	if _, _, _, err := invoke(context.Background(), conn, MethodMachineGet, pbStr(1, "mch_a")); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("missing token: %v", err)
	}
	bad := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer nope")
	if _, _, _, err := invoke(bad, conn, MethodMachineGet, pbStr(1, "mch_a")); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("invalid token: %v", err)
	}

	b, err := os.ReadFile(auditPath)
	if err != nil {
		t.Fatal(err)
	}
	log := string(b)
	for _, want := range []string{`"decision":"allow"`, `"decision":"deny"`, `"reason":"object_not_allowed"`, `"reason":"method_not_allowed"`, `"reason":"revoked"`} {
		if !strings.Contains(log, want) {
			t.Fatalf("audit log missing %s:\n%s", want, log)
		}
	}
}

func TestAdminSocketRevoke(t *testing.T) {
	rev, err := token.OpenRevocations("")
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(t.TempDir(), "admin.sock")
	a, err := startAdmin(sock, rev)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := Revoke(sock, "tok_admin"); err != nil {
		t.Fatal(err)
	}
	if !rev.IsRevoked("tok_admin") {
		t.Fatal("admin revoke did not reach the store")
	}
	if err := Revoke(sock, "bad jti"); err == nil {
		t.Fatal("invalid jti accepted")
	}
}
