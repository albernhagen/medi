package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// holds compares bytes only, so a block needs no real certificate in it.
func block(kind, body string) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: []byte(body)})
}

func fingerprintOf(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

func TestHolds(t *testing.T) {
	list := bytes.Join([][]byte{
		[]byte("# a comment between certificates\n"),
		block("CERTIFICATE", "first"),
		block("CERTIFICATE", "second"),
		block("PRIVATE KEY", "a key"),
	}, nil)
	for _, c := range []struct {
		name, fingerprint string
		want              bool
	}{
		{"the first certificate", fingerprintOf("first"), true},
		{"a later one, in capitals", strings.ToUpper(fingerprintOf("second")), true},
		{"one the list lacks", fingerprintOf("third"), false},
		{"a block that is not a certificate", fingerprintOf("a key"), false},
	} {
		if got := holds(list, c.fingerprint); got != c.want {
			t.Errorf("%s: holds = %t, want %t", c.name, got, c.want)
		}
	}
}

func TestRun_GivenAListWithoutTheRoot_ThenFailsAndNamesIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ca-certificates.crt")
	if err := os.WriteFile(path, block("CERTIFICATE", "another root"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if code := run([]string{path}, &stderr); code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	for _, part := range []string{
		"SwissSign RSA TLS Root CA 2022 - 1",
		"193144F431E0FDDB740717D4DE926A571133884B4360D30E272913CBE660CE41",
	} {
		if !strings.Contains(stderr.String(), part) {
			t.Errorf("the message does not name %q: %s", part, stderr.String())
		}
	}
}

func TestRun_GivenNoListToRead_ThenFails(t *testing.T) {
	var stderr bytes.Buffer
	if code := run([]string{filepath.Join(t.TempDir(), "missing.crt")}, &stderr); code != 1 {
		t.Errorf("a missing file: exit code %d, want 1", code)
	}
	if code := run(nil, &stderr); code != 2 {
		t.Errorf("no argument: exit code %d, want 2", code)
	}
}
