// Command mockproviders stands in for every outside service Medi calls, with made-up data (MEDI-669,
// ADR-0259), so the unchanged API and jobs run with no internet and no keys. It is a test tool: the
// production image does not hold it (apps/api/Dockerfile).
//
// It is an HTTPS proxy. Go's default transport reads HTTPS_PROXY and SSL_CERT_FILE, so a program started
// with both set sends its outside calls here and trusts the answers:
//
//	go run ./cmd/mockproviders -ca-out /tmp/medi-mock-ca.pem
//	HTTPS_PROXY=http://127.0.0.1:8090 SSL_CERT_FILE=/tmp/medi-mock-ca.pem go run ./cmd/api
//
// Go reads SSL_CERT_FILE on Linux only: on a Mac use compose.mock.yaml.
//
// It never connects out. A host or path with no stand-in is answered 502 and listed under "unmocked" in
// GET /_mock/log. POST /_mock/fail?host=...&status=503 makes one service fail until status=0, and
// POST /_mock/set?key=video&value=new|none|old|bad picks the video scenario (docs/features/mock-data.md).
//
// The certificate authority's key is made at start and stays in memory; only its certificate is written.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // the answers are dated in the asked time zone, whatever the machine has
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("mockproviders", flag.ContinueOnError)
	flags.SetOutput(stderr)
	listen := flags.String("listen", "127.0.0.1:8090", "the address to listen on: loopback only, unless -any-address")
	anyAddress := flags.Bool("any-address", false, "allow a -listen address other machines can reach; for the compose container, whose port is published on 127.0.0.1")
	recorded := flags.String("recorded", "internal", "the folder that holds the recorded answers, apps/api/internal")
	caOut := flags.String("ca-out", "", "the file to write the CA certificate to, for SSL_CERT_FILE (required)")
	if len(args) == 1 && args[0] == "healthcheck" {
		return healthcheck("127.0.0.1:8090")
	}
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *caOut == "" {
		fmt.Fprintln(stderr, "usage: mockproviders -ca-out <file> [-listen 127.0.0.1:8090] [-recorded internal]")
		return 2
	}
	if !*anyAddress && !loopback(*listen) {
		fmt.Fprintf(stderr, "mockproviders: -listen %s is not a loopback address, so other machines could use it. Nothing was started.\n", *listen)
		return 2
	}
	logger := slog.New(slog.NewTextHandler(stderr, nil))
	server, err := newServer(*recorded, time.Now, logger)
	if err != nil {
		fmt.Fprintf(stderr, "mockproviders: %v\n", err)
		return 1
	}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		fmt.Fprintf(stderr, "mockproviders: %v\n", err)
		return 1
	}
	if err := writeFile(*caOut, server.ca.certPEM); err != nil {
		_ = listener.Close()
		fmt.Fprintf(stderr, "mockproviders: write the CA certificate: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Made-up answers for %d hosts on %s. CA certificate: %s\n", len(server.hosts), listener.Addr(), *caOut)
	if err := server.serve(ctx, listener); err != nil {
		fmt.Fprintf(stderr, "mockproviders: %v\n", err)
		return 1
	}
	return 0
}

// loopback reports whether only this machine can reach the listen address.
func loopback(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// writeFile replaces path in one step, so a program that starts meanwhile never reads half a certificate.
func writeFile(path string, body []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ca-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(body)
	// Other containers read it as another user; a certificate is public.
	if err = errors.Join(err, tmp.Chmod(0o644), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// healthcheck is the container's health check: the image has no shell or curl.
func healthcheck(address string) int {
	client := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{}}
	resp, err := client.Get("http://" + address + logPath)
	if err != nil {
		return 1
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		return 1
	}
	return 0
}
