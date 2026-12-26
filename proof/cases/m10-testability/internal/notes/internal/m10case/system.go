package m10case

import (
	"crypto/x509"
	"mime"
	"time"
)

func System() (*x509.CertPool, string, error) {
	if _, err := time.LoadLocation("Europe/Paris"); err != nil {
		return nil, "", err
	}
	pool, err := x509.SystemCertPool()
	return pool, mime.TypeByExtension(".html"), err
}
