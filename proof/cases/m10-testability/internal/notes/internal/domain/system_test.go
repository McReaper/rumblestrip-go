package domain_test

import (
	"crypto/x509"
	"mime"
	"strings"
	"testing"
	"time"
)

func TestATestMayReadTheSystemsFiles(t *testing.T) {
	utc, err := time.LoadLocation("UTC")
	if err != nil || utc.String() != "UTC" {
		t.Fatalf("UTC loads as %v: %v", utc, err)
	}
	if kind := mime.TypeByExtension(".html"); !strings.HasPrefix(kind, "text/html") {
		t.Errorf(".html is %q", kind)
	}
	if pool, err := x509.SystemCertPool(); pool == nil && err == nil {
		t.Error("no pool and no error")
	}
}
