package signin

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/bezmoradi/zest/internal/core/keys/domain"
)

const (
	OpenRouterName     = "OpenRouter"
	OpenRouterCallback = "/callback"
	keyPagePath        = "/auth"
	keyExchangePath    = "/auth/keys"
	keyLabel           = "Zest"
	listensOn          = "127.0.0.1"
	documented         = "localhost"
)

type OpenRouter struct {
	page     string
	exchange string
	proof    Proof
	state    string
	client   *Client
}

func NewOpenRouter(baseURL string) (*OpenRouter, error) {
	base, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("the base URL of %s can't be used: %w", OpenRouterName, err)
	}
	page := url.URL{Scheme: base.Scheme, Host: base.Host, Path: keyPagePath}
	return &OpenRouter{
		page:     page.String(),
		exchange: strings.TrimSuffix(baseURL, "/") + keyExchangePath,
		proof:    NewProof(),
		state:    Random(),
		client:   NewClient(OpenRouterName),
	}, nil
}

func (s *OpenRouter) Address(redirect string) string {
	values := s.values()
	values.Set("callback_url", strings.Replace(redirect, listensOn, documented, 1))
	values.Set("state", s.state)
	return s.page + "?" + values.Encode()
}

func (s *OpenRouter) CodeAddress() string {
	return s.page + "?" + s.values().Encode()
}

func (s *OpenRouter) values() url.Values {
	return url.Values{
		"code_challenge":        {s.proof.Challenge},
		"code_challenge_method": {ChallengeMethod},
		"key_label":             {keyLabel},
	}
}

func (s *OpenRouter) Key(ctx context.Context, code string) (domain.Key, error) {
	answer, err := s.client.PostJSON(ctx, s.exchange, map[string]string{"code": code, "code_verifier": s.proof.Verifier, "code_challenge_method": ChallengeMethod})
	if err != nil {
		return domain.Key{}, err
	}
	var body struct {
		Key   string `json:"key"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	bad := json.Unmarshal(answer.Body, &body)
	reason := quotable(body.Error.Message, code, s.proof.Verifier)
	switch {
	case answer.Status != http.StatusOK && bad == nil && reason != "":
		return domain.Key{}, fmt.Errorf("%s refused the sign-in: %s", OpenRouterName, reason)
	case answer.Status != http.StatusOK:
		return domain.Key{}, fmt.Errorf("%s refused the sign-in with status %d", OpenRouterName, answer.Status)
	case bad != nil || body.Key == "":
		return domain.Key{}, fmt.Errorf("%s's answer to the sign-in holds no key", OpenRouterName)
	}
	return domain.NewKey(body.Key)
}
