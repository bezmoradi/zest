package github

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/bezmoradi/zest/internal/core/releases/domain"
	"github.com/bezmoradi/zest/internal/core/releases/ports"
)

const (
	LatestURL   = "https://api.github.com/repos/bezmoradi/zest/releases/latest"
	Timeout     = 3 * time.Second
	maxBodySize = 1 << 20
	apiVersion  = "2022-11-28"
	userAgent   = "zest"
)

var (
	ErrBadURL      = errors.New("the release source URL must be an absolute http or https URL")
	ErrUserinfo    = errors.New("the release source URL must not hold a user name or password")
	ErrFragment    = errors.New("the release source URL must not have a fragment")
	ErrPlainHTTP   = errors.New("the release source URL must use https (http is allowed only for 127.0.0.1, ::1 and localhost)")
	ErrStatus      = errors.New("the release source answered with an unexpected status")
	ErrBody        = errors.New("the release source's answer isn't a release")
	ErrBodyTooLong = errors.New("the release source's answer is larger than 1 MiB")
)

type Source struct {
	url    string
	client *http.Client
}

var _ ports.ReleaseSource = (*Source)(nil)

func New(rawURL string) (*Source, error) {
	u, err := parseSourceURL(rawURL)
	if err != nil {
		return nil, err
	}
	return &Source{
		url: u.String(),
		client: &http.Client{
			Timeout: Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func parseSourceURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(rawURL)
	switch {
	case err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "":
		return nil, ErrBadURL
	case u.User != nil:
		return nil, ErrUserinfo
	case u.Fragment != "":
		return nil, ErrFragment
	}
	if u.Scheme == "http" && !loopback(u.Hostname()) {
		return nil, ErrPlainHTTP
	}
	return u, nil
}

func loopback(host string) bool {
	switch host {
	case "127.0.0.1", "::1", "localhost":
		return true
	}
	return false
}

const lookingFormat = "looking for a newer release: %w"

type wireRelease struct {
	TagName    string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

func (s *Source) Latest(ctx context.Context) (_ domain.Release, err error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return domain.Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", apiVersion)
	req.Header.Set("User-Agent", userAgent)
	res, err := s.client.Do(req)
	if err != nil {
		return domain.Release{}, fmt.Errorf(lookingFormat, &ConnectionError{Err: err})
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the response: %w", cerr))
		}
	}()
	if res.StatusCode != http.StatusOK {
		if _, derr := io.Copy(io.Discard, io.LimitReader(res.Body, maxBodySize)); derr != nil {
			return domain.Release{}, errors.Join(fmt.Errorf("%w: %d", ErrStatus, res.StatusCode), fmt.Errorf("reading the rest of the response: %w", derr))
		}
		return domain.Release{}, fmt.Errorf("%w: %d", ErrStatus, res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBodySize+1))
	if err != nil {
		return domain.Release{}, fmt.Errorf(lookingFormat, &ConnectionError{Err: err})
	}
	if len(body) > maxBodySize {
		return domain.Release{}, ErrBodyTooLong
	}
	var wire wireRelease
	if err := json.Unmarshal(body, &wire); err != nil {
		return domain.Release{}, ErrBody
	}
	return domain.Release{Tag: wire.TagName, Draft: wire.Draft, Prerelease: wire.Prerelease}, nil
}
