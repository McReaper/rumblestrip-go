package infra

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// SSO asks the company's login service who a token belongs to.
type SSO struct {
	client *http.Client
	url    string
}

// NewSSO talks to the login service at url.
func NewSSO(url string) *SSO {
	return &SSO{client: &http.Client{Timeout: 10 * time.Second}, url: url}
}

// Who returns the user a token belongs to.
func (s *SSO) Who(ctx context.Context, token string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return "", fmt.Errorf("sso: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := s.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("sso: %w", err)
	}
	defer resp.Body.Close()
	return resp.Header.Get("X-User"), nil
}
