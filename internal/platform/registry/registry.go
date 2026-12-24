// Package registry asks a container registry whether an image is
// published, through the OCI distribution API ghcr.io speaks.
package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Client asks one registry.
type Client struct {
	Base string // https://ghcr.io
	HTTP *http.Client
}

// GHCR is GitHub's container registry, where Rumblestrip publishes its image.
func GHCR() Client {
	return Client{Base: "https://ghcr.io", HTTP: &http.Client{Timeout: 30 * time.Second}}
}

// Published reports whether repo (owner/name) has an image under tag. It
// asks as anyone does, so it sees a public image only.
func (c Client) Published(ctx context.Context, repo, tag string) (bool, error) {
	if !regexp.MustCompile(`^[a-z0-9._-]+/[a-z0-9._-]+$`).MatchString(repo) || !regexp.MustCompile(`^[A-Za-z0-9._-]+$`).MatchString(tag) {
		return false, fmt.Errorf("%s:%s: no image name", repo, tag)
	}
	token, err := c.token(ctx, repo)
	if err != nil {
		return false, err
	}
	owner, name, _ := strings.Cut(repo, "/")
	status, _, err := c.do(ctx, call{http.MethodHead, []string{"v2", owner, name, "manifests", tag}, nil, token})
	switch {
	case err != nil:
		return false, err
	case status == http.StatusNotFound:
		return false, nil
	case status/100 != 2:
		return false, fmt.Errorf("%s:%s: the registry answered %d", repo, tag, status)
	}
	return true, nil
}

// WHY: the registry hands anyone a pull token for a public repository; a
// request without one is refused.
func (c Client) token(ctx context.Context, repo string) (string, error) {
	status, body, err := c.do(ctx, call{http.MethodGet, []string{"token"}, url.Values{"scope": {"repository:" + repo + ":pull"}}, ""})
	if err == nil && status != http.StatusOK {
		err = fmt.Errorf("the registry's token for %s: %d", repo, status)
	}
	if err != nil {
		return "", err
	}
	var t struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &t); err != nil || t.Token == "" {
		return "", errors.Join(errors.New("the registry gave no token for "+repo), err)
	}
	return t.Token, nil
}

// WHY: the request is built where it's sent, from its parts: its path
// under the base as segments, each escaped, its query, and its pull token.
type call struct {
	method string
	path   []string
	query  url.Values
	token  string
}

func (c Client) do(ctx context.Context, k call) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, k.method, c.url(k), http.NoBody)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Accept", strings.Join([]string{
		"application/vnd.oci.image.index.v1+json", "application/vnd.oci.image.manifest.v1+json",
		"application/vnd.docker.distribution.manifest.list.v2+json", "application/vnd.docker.distribution.manifest.v2+json",
		"application/json",
	}, ", "))
	if k.token != "" {
		req.Header.Set("Authorization", "Bearer "+k.token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	// WHY: Do answers whenever err is nil, but Nil safety can't see it.
	if resp == nil {
		return 0, nil, errors.New("the registry gave no answer")
	}
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, body, errors.Join(rerr, resp.Body.Close())
}

// WHY: each segment is escaped, so none can climb out of the base or add
// a segment of its own.
func (c Client) url(k call) string {
	segments := make([]string, len(k.path))
	for i, p := range k.path {
		segments[i] = url.PathEscape(p)
	}
	u := strings.TrimSuffix(c.Base, "/") + "/" + strings.Join(segments, "/")
	if k.query != nil {
		u += "?" + k.query.Encode()
	}
	return u
}
