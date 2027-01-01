package main

import (
	"os"
	"strings"
	"testing"
)

// The distroless list lacks roots the build image's list has, so British Columbia's snow readings failed in
// production (MEDI-917). Both images must check the build image's list, then copy it over the runtime's.
func TestBothImagesTakeTheCheckedCertificateListFromTheBuildStage(t *testing.T) {
	const (
		check = "\nRUN go run ./cmd/rootcheck /etc/ssl/certs/ca-certificates.crt\n"
		list  = "\nCOPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt\n"
	)
	for _, path := range []string{"../../Dockerfile", "../mockproviders/Dockerfile"} {
		dockerfile, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		last := strings.LastIndex(string(dockerfile), "\nFROM ")
		if last < 0 {
			t.Fatalf("%s: no runtime stage", path)
		}
		build, runtime := string(dockerfile[:last]), string(dockerfile[last:])
		if !strings.Contains(build, check) {
			t.Errorf("%s: the build stage does not check its certificate list", path)
		}
		if !strings.Contains(runtime, list) {
			t.Errorf("%s: the runtime stage does not copy the build stage's certificate list", path)
		}
	}
}
