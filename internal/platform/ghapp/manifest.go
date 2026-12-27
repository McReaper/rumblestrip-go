package ghapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Created is the App GitHub created from a manifest: what rumblestrip app
// exec needs to act as it.
type Created struct {
	ID       int64  `json:"id"`
	Slug     string `json:"slug"`
	ClientID string `json:"client_id"`
	PEM      string `json:"pem"`
}

// Exchanger trades the code GitHub's redirect carries, at the end of its
// manifest flow, for the new App.
type Exchanger struct {
	Client  *http.Client
	BaseURL string // https://api.github.com
}

// Exchange returns the App the code names, its private key included.
func (e Exchanger) Exchange(ctx context.Context, code string) (a Created, err error) {
	u := strings.TrimSuffix(e.BaseURL, "/") + "/app-manifests/" + url.PathEscape(code) + "/conversions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, nil)
	if err != nil {
		return Created{}, fmt.Errorf("rumblestrip init app: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := e.Client.Do(req)
	if err != nil {
		return Created{}, fmt.Errorf("rumblestrip init app: %w", err)
	}
	// WHY: Do answers whenever err is nil, but Nil safety can't see it.
	if res == nil {
		return Created{}, errors.New("rumblestrip init app: GitHub gave no answer")
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if res.StatusCode != http.StatusCreated {
		body, rerr := io.ReadAll(io.LimitReader(res.Body, 4096))
		return Created{}, errors.Join(fmt.Errorf("rumblestrip init app: GitHub answered %s: %s", res.Status, strings.TrimSpace(string(body))), rerr)
	}
	if err := json.NewDecoder(res.Body).Decode(&a); err != nil {
		return Created{}, fmt.Errorf("rumblestrip init app: GitHub's answer: %w", err)
	}
	if a.Slug == "" || a.PEM == "" {
		return Created{}, fmt.Errorf("rumblestrip init app: GitHub's answer holds no app")
	}
	return a, nil
}
