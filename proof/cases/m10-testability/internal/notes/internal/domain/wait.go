package domain

import (
	"net/http"
	"net/url"
	"path/filepath"
	"time"
)

func Fetch(raw string) (string, error) {
	time.Sleep(time.Second)
	<-time.After(time.Second)
	<-time.Tick(time.Second)
	time.NewTimer(time.Second).Stop()
	time.NewTicker(time.Second).Stop()
	time.AfterFunc(time.Second, func() {}).Stop()
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	return filepath.Base(u.Path) + http.MethodGet, nil
}
