package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/core/releases/domain"
	"github.com/bezmoradi/zest/internal/core/releases/ports"
)

const (
	DownloadURL  = "https://github.com/bezmoradi/zest/releases/download/"
	downloadPath = "/bezmoradi/zest/releases/download/"
	AssetTimeout = 5 * time.Minute
)

var gitHubAssetHosts = []string{"release-assets.githubusercontent.com", "objects.githubusercontent.com"}

var (
	ErrRedirectElsewhere = errors.New("isn't where the release source serves its assets")
	ErrRedirectAgain     = errors.New("the download redirected more than once")
	ErrAssetTooLarge     = errors.New("the release asset is larger than Zest downloads")
)

type ConnectionError struct{ Err error }

func (e *ConnectionError) Error() string { return e.Err.Error() }

func (e *ConnectionError) Unwrap() error { return e.Err }

type Assets struct {
	base   *url.URL
	client *http.Client
}

var _ ports.AssetSource = (*Assets)(nil)

func NewAssets(sourceURL string) (*Assets, error) {
	source, err := parseSourceURL(sourceURL)
	if err != nil {
		return nil, err
	}
	base, err := url.Parse(DownloadURL)
	if err != nil {
		return nil, err
	}
	allowed := gitHubAssetHost
	if sourceURL != LatestURL {
		base = &url.URL{Scheme: source.Scheme, Host: source.Host, Path: downloadPath}
		allowed = func(u *url.URL) bool {
			return u.Scheme == source.Scheme && strings.EqualFold(u.Host, source.Host) && u.User == nil
		}
	}
	return &Assets{
		base: base,
		client: &http.Client{
			Timeout: AssetTimeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) > 1 {
					return ErrRedirectAgain
				}
				if !allowed(req.URL) {
					return fmt.Errorf("the download redirected to %s, which %w", req.URL.Host, ErrRedirectElsewhere)
				}
				return nil
			},
		},
	}, nil
}

func gitHubAssetHost(u *url.URL) bool {
	return u.Scheme == "https" && u.Port() == "" && u.User == nil && slices.Contains(gitHubAssetHosts, strings.ToLower(u.Hostname()))
}

func (a *Assets) Asset(ctx context.Context, release domain.Version, name string, limit int64) ([]byte, error) {
	data, err := a.download(ctx, a.base.JoinPath(release.String(), name).String(), limit)
	if err != nil {
		return nil, fmt.Errorf("downloading %s of %s: %w", name, release, err)
	}
	return data, nil
}

func (a *Assets) download(ctx context.Context, rawURL string, limit int64) (_ []byte, err error) {
	ctx, cancel := context.WithTimeout(ctx, AssetTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("User-Agent", userAgent)
	res, err := a.client.Do(req)
	if err != nil {
		if urlErr, ok := errors.AsType[*url.Error](err); ok && (errors.Is(err, ErrRedirectElsewhere) || errors.Is(err, ErrRedirectAgain)) {
			return nil, urlErr.Err
		}
		return nil, &ConnectionError{Err: err}
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the response: %w", cerr))
		}
	}()
	if res.StatusCode != http.StatusOK {
		if _, derr := io.Copy(io.Discard, io.LimitReader(res.Body, maxBodySize)); derr != nil {
			return nil, errors.Join(fmt.Errorf("%w: %d", ErrStatus, res.StatusCode), fmt.Errorf("reading the rest of the response: %w", derr))
		}
		return nil, fmt.Errorf("%w: %d", ErrStatus, res.StatusCode)
	}
	if res.ContentLength > limit {
		return nil, fmt.Errorf("%w (%d bytes at most)", ErrAssetTooLarge, limit)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, &ConnectionError{Err: err}
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("%w (%d bytes at most)", ErrAssetTooLarge, limit)
	}
	return body, nil
}
