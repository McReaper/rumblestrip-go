package domain

import (
	"crypto/x509"
	"mime"
	"time"
)

func InParis(at time.Time) (time.Time, error) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		return time.Time{}, err
	}
	return at.In(paris), nil
}

func Kind(ext string) string {
	return mime.TypeByExtension(ext)
}

func Roots() (*x509.CertPool, error) {
	return x509.SystemCertPool()
}

func Extensions(kind string) ([]string, error) {
	return mime.ExtensionsByType(kind)
}

func Here(at time.Time) time.Time {
	return at.In(time.Local)
}

func Mine(at time.Time) time.Time {
	return at.Local()
}
