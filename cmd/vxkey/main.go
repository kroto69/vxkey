package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"google.golang.org/grpc"

	"vxkey/internal/audit"
	"vxkey/internal/proxy"
	"vxkey/internal/token"
)

type repeated []string

func (r *repeated) String() string { return strings.Join(*r, ",") }
func (r *repeated) Set(v string) error {
	if v == "" {
		return errors.New("empty value")
	}
	*r = append(*r, v)
	return nil
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "keygen":
		err = cmdKeygen(os.Args[2:])
	case "mint":
		err = cmdMint(os.Args[2:])
	case "verify":
		err = cmdVerify(os.Args[2:])
	case "revoke":
		err = cmdRevoke(os.Args[2:])
	case "serve":
		err = cmdServe(os.Args[2:])
	case "help", "-h", "--help":
		usage()
	default:
		usage()
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "vxkey:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `vxkey — scoped capability gateway for the virtax control API

usage:
  vxkey keygen  [--out-dir DIR] [--force]
  vxkey mint    --key private.key --method M [--method M...] [--machine ID...]
                [--disk ID...] [--secret STORE/NAME...] [--ttl 10m] [--sub NAME] [--out FILE]
  vxkey verify  [--pubkey public.key] TOKEN
  vxkey revoke  [--admin-sock /tmp/vxkey.sock] JTI
  vxkey serve   --upstream HOST:PORT [--listen 127.0.0.1:8443]
                [--upstream-key KEY | VXKEY_UPSTREAM_KEY env] [--upstream-ca PEM]
                [--pubkey public.key] [--audit-log vxkey-audit.jsonl]
                [--revoke-file vxkey-revoked.json] [--admin-sock /tmp/vxkey.sock]
                [--tls-cert PEM --tls-key PEM]
`)
}

func fs(name string) *flag.FlagSet {
	f := flag.NewFlagSet(name, flag.ContinueOnError)
	f.SetOutput(os.Stderr)
	return f
}

func cmdKeygen(args []string) error {
	f := fs("keygen")
	dir := f.String("out-dir", ".", "directory for private.key and public.key")
	force := f.Bool("force", false, "overwrite existing key files")
	if err := f.Parse(args); err != nil {
		return err
	}
	pub, priv, err := token.GenerateKeypair()
	if err != nil {
		return err
	}
	privPath := *dir + "/private.key"
	pubPath := *dir + "/public.key"
	if err := writeNew(privPath, []byte(token.EncodeKey(priv)+"\n"), 0o600, *force); err != nil {
		return err
	}
	if err := writeNew(pubPath, []byte(token.EncodeKey(pub)+"\n"), 0o644, *force); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "wrote %s and %s\n", privPath, pubPath)
	return nil
}

func writeNew(path string, data []byte, mode os.FileMode, force bool) error {
	flags := os.O_WRONLY | os.O_CREATE
	if force {
		flags |= os.O_TRUNC
	} else {
		flags |= os.O_EXCL
	}
	f, err := os.OpenFile(path, flags, mode)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func cmdMint(args []string) error {
	f := fs("mint")
	keyPath := f.String("key", "private.key", "signing private key")
	ttl := f.Duration("ttl", 10*time.Minute, "token lifetime")
	sub := f.String("sub", "", "subject, for example ci-runner-42")
	out := f.String("out", "", "also write the token to this file (0600)")
	var methods, machines, disks, secrets repeated
	f.Var(&methods, "method", "allowed full gRPC method (repeatable)")
	f.Var(&machines, "machine", "allowed machine ID (repeatable)")
	f.Var(&disks, "disk", "allowed disk ID (repeatable)")
	f.Var(&secrets, "secret", "allowed secret as STORE/NAME (repeatable)")
	if err := f.Parse(args); err != nil {
		return err
	}
	if len(methods) == 0 {
		return errors.New("at least one --method is required (deny-by-default)")
	}
	if *ttl <= 0 {
		return errors.New("--ttl must be positive")
	}
	key, err := token.LoadPrivateKey(*keyPath)
	if err != nil {
		return err
	}
	now := time.Now()
	c := token.Claims{
		JTI:     token.NewID(),
		Sub:     *sub,
		Iat:     now.Unix(),
		Exp:     now.Add(*ttl).Unix(),
		Methods: methods,
		Objects: map[string][]string{},
	}
	if len(machines) > 0 {
		c.Objects["machine"] = machines
	}
	if len(disks) > 0 {
		c.Objects["disk"] = disks
	}
	if len(secrets) > 0 {
		c.Objects["secret"] = secrets
	}
	compact, err := token.Sign(c, key)
	if err != nil {
		return err
	}
	if *out != "" {
		if err := writeNew(*out, []byte(compact+"\n"), 0o600, true); err != nil {
			return err
		}
	}
	fmt.Println(compact)
	return nil
}

func cmdVerify(args []string) error {
	f := fs("verify")
	pubPath := f.String("pubkey", "public.key", "verifying public key")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 1 {
		return errors.New("usage: vxkey verify [--pubkey public.key] TOKEN")
	}
	pub, err := token.LoadPublicKey(*pubPath)
	if err != nil {
		return err
	}
	c, err := token.Parse(f.Arg(0), pub)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}

func cmdRevoke(args []string) error {
	f := fs("revoke")
	sock := f.String("admin-sock", "/tmp/vxkey.sock", "gateway admin Unix socket")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 1 {
		return errors.New("usage: vxkey revoke [--admin-sock PATH] JTI")
	}
	if err := proxy.Revoke(*sock, f.Arg(0)); err != nil {
		return err
	}
	fmt.Println("revoked", f.Arg(0))
	return nil
}

func cmdServe(args []string) error {
	f := fs("serve")
	listen := f.String("listen", "127.0.0.1:8443", "client-facing listen address")
	upstream := f.String("upstream", "", "virtax control API target, e.g. 10.0.0.2:443")
	upstreamKey := f.String("upstream-key", "", "real cluster API key (prefer VXKEY_UPSTREAM_KEY)")
	upstreamCA := f.String("upstream-ca", "", "PEM bundle for an https upstream")
	pubPath := f.String("pubkey", "public.key", "token verifying public key")
	auditPath := f.String("audit-log", "vxkey-audit.jsonl", "JSONL decision log; empty disables")
	revokePath := f.String("revoke-file", "vxkey-revoked.json", "persistent revocation list")
	adminSock := f.String("admin-sock", "/tmp/vxkey.sock", "Unix socket for live revoke; empty disables")
	tlsCert := f.String("tls-cert", "", "PEM certificate for client-facing TLS")
	tlsKey := f.String("tls-key", "", "PEM key for client-facing TLS")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *upstream == "" {
		return errors.New("--upstream is required")
	}
	key := *upstreamKey
	if key == "" {
		key = os.Getenv("VXKEY_UPSTREAM_KEY")
	}
	if key == "" {
		return errors.New("set VXKEY_UPSTREAM_KEY or pass --upstream-key")
	}
	if *upstreamKey != "" {
		fmt.Fprintln(os.Stderr, "vxkey: warning: --upstream-key is visible in argv; prefer VXKEY_UPSTREAM_KEY")
	}
	pub, err := token.LoadPublicKey(*pubPath)
	if err != nil {
		return err
	}
	rev, err := token.OpenRevocations(*revokePath)
	if err != nil {
		return err
	}
	auditLog, err := audit.Open(*auditPath)
	if err != nil {
		return err
	}
	defer auditLog.Close()

	gw, err := proxy.NewServer(proxy.Config{
		Upstream:    *upstream,
		UpstreamKey: key,
		UpstreamCA:  *upstreamCA,
		PubKey:      pub,
		Revocations: rev,
		Audit:       auditLog,
		TLSCert:     *tlsCert,
		TLSKey:      *tlsKey,
		AdminSock:   *adminSock,
	})
	if err != nil {
		return err
	}
	defer gw.Stop()

	lis, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	scheme := "grpc"
	if *tlsCert != "" {
		scheme = "grpcs"
	}
	fmt.Fprintf(os.Stderr, "vxkey: serving %s://%s -> %s\n", scheme, lis.Addr(), *upstream)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		gw.Stop()
	}()
	cleanupDone := make(chan struct{})
	defer close(cleanupDone)
	go func() {
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				_ = rev.Cleanup(time.Now().Unix())
			case <-cleanupDone:
				return
			}
		}
	}()
	if err := gw.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		return err
	}
	return nil
}
