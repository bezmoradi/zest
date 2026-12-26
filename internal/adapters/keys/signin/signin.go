package signin

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	ChallengeMethod = "S256"
	maxAnswerBytes  = 1 << 20
	maxReasonRunes  = 300
	formType        = "application/x-www-form-urlencoded"
	jsonType        = "application/json"
	requestTimeout  = 30 * time.Second
)

type Proof struct {
	Verifier  string
	Challenge string
}

func NewProof() Proof {
	verifier := Random() + Random()
	sum := sha256.Sum256([]byte(verifier))
	return Proof{Verifier: verifier, Challenge: base64.RawURLEncoding.EncodeToString(sum[:])}
}

func Random() string {
	return rand.Text()
}

type Answer struct {
	Status int
	Body   []byte
}

type Client struct {
	service string
	http    *http.Client
}

func NewClient(service string) *Client {
	return &Client{service: service, http: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (c *Client) Get(ctx context.Context, address string) (Answer, error) {
	return c.send(ctx, http.MethodGet, address, "", nil)
}

func (c *Client) PostForm(ctx context.Context, address string, form url.Values) (Answer, error) {
	return c.send(ctx, http.MethodPost, address, formType, []byte(form.Encode()))
}

func (c *Client) PostJSON(ctx context.Context, address string, body any) (Answer, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return Answer{}, fmt.Errorf("writing the request to %s: %w", c.service, err)
	}
	return c.send(ctx, http.MethodPost, address, jsonType, data)
}

func (c *Client) send(ctx context.Context, method, address, contentType string, body []byte) (_ Answer, err error) {
	ctx, stop := context.WithTimeout(ctx, requestTimeout)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return Answer{}, fmt.Errorf("the address of %s's sign-in can't be used: %w", c.service, err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", jsonType)
	res, err := c.http.Do(req)
	if err != nil {
		return Answer{}, c.failure("can't reach %s's sign-in: %w", err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the answer of %s's sign-in: %w", c.service, cerr))
		}
	}()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxAnswerBytes+1))
	if err != nil {
		return Answer{}, c.failure("reading the answer of %s's sign-in: %w", err)
	}
	if len(data) > maxAnswerBytes {
		return Answer{}, fmt.Errorf("the answer of %s's sign-in is larger than 1 MiB", c.service)
	}
	return Answer{Status: res.StatusCode, Body: data}, nil
}

func (c *Client) failure(format string, err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return fmt.Errorf("stopped before %s's sign-in answered", c.service)
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%s's sign-in didn't answer in time", c.service)
	}
	return fmt.Errorf(format, c.service, withoutAddress(err))
}

func withoutAddress(err error) error {
	if failed, ok := errors.AsType[*url.Error](err); ok {
		return failed.Err
	}
	return err
}

func quotable(reason string, sent ...string) string {
	if slices.ContainsFunc(sent, func(secret string) bool { return secret != "" && strings.Contains(reason, secret) }) {
		return ""
	}
	reason = strings.Join(strings.Fields(reason), " ")
	if runes := []rune(reason); len(runes) > maxReasonRunes {
		return string(runes[:maxReasonRunes]) + "…"
	}
	return reason
}
