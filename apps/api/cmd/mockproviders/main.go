// Command mockproviders is a test tool (MEDI-669, ADR-0285): an HTTPS proxy that answers for every outside
// service Medi calls, with made-up data. The API and the jobs run unchanged. HTTPS_PROXY sends their outside
// calls here, and SSL_CERT_FILE makes them trust the certificate authority this tool makes when it starts.
//
//	mockproviders -ca /tmp/mock-ca.pem
//	HTTPS_PROXY=http://127.0.0.1:8899 SSL_CERT_FILE=/tmp/mock-ca.pem ./bin/api
//
// It never connects to anything: a host or path with no stand-in answers 502 and is listed as unmocked. It is
// not in the production image (cmd/mockproviders/Dockerfile builds its own). docs/features/mock-data.md says
// how to use it.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // the answers are dated in each place's time zone, in any image
)

const defaultListen = "127.0.0.1:8899"

const usage = `usage: mockproviders -ca <file to write the CA certificate to> [-listen 127.0.0.1:8899] [-fixtures internal]
       mockproviders healthcheck`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "healthcheck" {
		return healthcheck(stderr)
	}
	flags := flag.NewFlagSet("mockproviders", flag.ContinueOnError)
	flags.SetOutput(stderr)
	listen := flags.String("listen", defaultListen, "the address to listen on; a loopback one unless -in-compose")
	caFile := flags.String("ca", "", "the file to write the CA certificate to, for SSL_CERT_FILE (required)")
	fixtures := flags.String("fixtures", "internal", "apps/api/internal, for the recorded answers in its testdata folders")
	inCompose := flags.Bool("in-compose", false, "allow an address that is not loopback; only for the container in compose.mock.yaml")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *caFile == "" {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if err := checkListen(*listen, *inCompose); err != nil {
		fmt.Fprintf(stderr, "mockproviders: %v\n", err)
		return 2
	}
	recorded, err := loadRecorded(os.DirFS(*fixtures))
	if err != nil {
		fmt.Fprintf(stderr, "mockproviders: read the recorded answers under %s: %v\n", *fixtures, err)
		return 1
	}
	p, err := newProxy(recorded, time.Now)
	if err != nil {
		fmt.Fprintf(stderr, "mockproviders: %v\n", err)
		return 1
	}
	defer p.close()
	// The certificate only: the key stays in this process.
	if err := os.WriteFile(*caFile, p.ca.certPEM, 0o644); err != nil {
		fmt.Fprintf(stderr, "mockproviders: write the CA certificate: %v\n", err)
		return 1
	}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		fmt.Fprintf(stderr, "mockproviders: %v\n", err)
		return 1
	}
	server := &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		_ = server.Close()
	}()
	fmt.Fprintf(stdout, "Made-up answers for %d hosts on %s. CA certificate: %s\n", len(p.hosts), listener.Addr(), *caFile)
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(stderr, "mockproviders: %v\n", err)
		return 1
	}
	return 0
}

// checkListen refuses an address other machines could reach, unless the tool runs in compose, where the port
// is published on 127.0.0.1 only.
func checkListen(address string, inCompose bool) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("-listen %q is not host:port", address)
	}
	if ip := net.ParseIP(host); inCompose || host == "localhost" || (ip != nil && ip.IsLoopback()) {
		return nil
	}
	return fmt.Errorf("-listen %q is not a loopback address: other machines could reach the made-up answers", address)
}

// healthcheck asks the tool on its default port for its log. The image has no shell or curl.
func healthcheck(stderr io.Writer) int {
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil}}
	resp, err := client.Get("http://" + defaultListen + "/_mock/log")
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintf(stderr, "/_mock/log answered %d\n", resp.StatusCode)
		return 1
	}
	return 0
}
