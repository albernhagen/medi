// Command rootcheck fails an image build when the trusted certificate list that the runtime image gets
// lacks a root an outside source needs (MEDI-917). The Dockerfiles run it in their build stage:
//
//	go run ./cmd/rootcheck /etc/ssl/certs/ca-certificates.crt
//
// It only reads the list. Nothing in Medi turns certificate checks off or makes an exception for a host.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"io"
	"os"
	"strings"
)

// The root www.env.gov.bc.ca's certificate leads to: British Columbia's snow readings. Debian's list in
// the distroless images did not have it (docs/runbooks/container-base-image-digests.md).
const (
	rootName        = "SwissSign RSA TLS Root CA 2022 - 1"
	rootFingerprint = "193144F431E0FDDB740717D4DE926A571133884B4360D30E272913CBE660CE41"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

// run returns 0 when the list holds the root, 1 when it does not or can't be read, and 2 on wrong use.
func run(args []string, stderr io.Writer) int {
	if len(args) != 1 {
		_, _ = fmt.Fprintln(stderr, "usage: rootcheck <PEM file of trusted certificates>")
		return 2
	}
	list, err := os.ReadFile(args[0])
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "rootcheck: %v\n", err)
		return 1
	}
	if !holds(list, rootFingerprint) {
		_, _ = fmt.Fprintf(stderr, "rootcheck: %s lacks the root certificate %q (SHA-256 fingerprint %s), "+
			"which www.env.gov.bc.ca needs\n", args[0], rootName, rootFingerprint)
		return 1
	}
	return 0
}

// holds reports whether a PEM list has the certificate with this SHA-256 fingerprint, written in hex.
func holds(list []byte, fingerprint string) bool {
	for {
		block, rest := pem.Decode(list)
		if block == nil {
			return false
		}
		sum := sha256.Sum256(block.Bytes)
		if block.Type == "CERTIFICATE" && strings.EqualFold(hex.EncodeToString(sum[:]), fingerprint) {
			return true
		}
		list = rest
	}
}
