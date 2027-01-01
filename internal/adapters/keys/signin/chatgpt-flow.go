package signin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/core/keys/domain"
)

const (
	ChatGPTCallback = "/auth/callback"
	authorizePath   = "/api/accounts/authorize"
	newClient       = "dynamic_agent_client"
	agentName       = "Zest"
	askConsent      = "consent"
	changesAccounts = "`zest key login --another-account` changes accounts"
	planScope       = "chatgpt.tokens.use.direct"
	scopes          = "openid profile email offline_access resource.invoke " + planScope
)

type ChatGPTSignIn struct {
	account *ChatGPT
	before  login
	fresh   bool
	proof   Proof
	state   string
	nonce   string
}

func (a *ChatGPT) Begin(ctx context.Context, another bool) (*ChatGPTSignIn, error) {
	var before login
	err := a.update(ctx, func(l login) (login, bool, error) {
		write := l.HostID == ""
		if write {
			id, err := newHostID()
			if err != nil {
				return l, false, err
			}
			l.HostID = id
		}
		before = l
		return l, write, nil
	})
	if err != nil {
		return nil, err
	}
	return &ChatGPTSignIn{account: a, before: before, fresh: another || !before.registered(a.issuer), proof: NewProof(), state: Random(), nonce: Random()}, nil
}

func (s *ChatGPTSignIn) Address(redirect string) string {
	values := url.Values{
		"client_id":             {s.before.ClientID},
		"ext_agent_host_id":     {s.before.HostID},
		"response_type":         {"code"},
		"redirect_uri":          {redirect},
		"scope":                 {scopes},
		"resource":              {s.account.resource},
		"state":                 {s.state},
		"nonce":                 {s.nonce},
		"code_challenge":        {s.proof.Challenge},
		"code_challenge_method": {ChallengeMethod},
	}
	switch {
	case s.fresh:
		values.Set("client_id", newClient)
		values.Set("agent_name_hint", agentName)
	case s.before.Email != "":
		values.Set("login_hint", s.before.Email)
	}
	if !s.fresh && s.before.PlanDeclined {
		values.Set("prompt", askConsent)
	}
	return s.account.issuer + authorizePath + "?" + values.Encode()
}

func (s *ChatGPTSignIn) clientOf(answer url.Values) (string, error) {
	given := answer.Get("client_id")
	switch {
	case s.fresh && (given == "" || given == newClient):
		return "", errors.New("ChatGPT's answer is incomplete: it gave Zest no client ID")
	case s.fresh:
		return given, nil
	case given != "" && given != s.before.ClientID:
		return "", errors.New("ChatGPT's answer is for another client ID than the saved one")
	}
	return s.before.ClientID, nil
}

func (s *ChatGPTSignIn) Finish(ctx context.Context, answer url.Values, redirect string) (email, warning string, err error) {
	a := s.account
	client, err := s.clientOf(answer)
	if err != nil {
		return "", "", err
	}
	step, stop := context.WithTimeout(ctx, stepTimeout)
	defer stop()
	got, err := a.token(step, url.Values{"grant_type": {"authorization_code"}, "client_id": {client}, "code": {answer.Get("code")}, "code_verifier": {s.proof.Verifier}, "redirect_uri": {redirect}, "resource": {a.resource}})
	if err != nil {
		return "", "", fmt.Errorf("ending the sign-in failed, so nothing was stored: %w", err)
	}
	if err := s.accept(step, client, got, &email, &warning); err != nil {
		return "", "", s.refused(ctx, client, got, err)
	}
	return email, warning, nil
}

func (s *ChatGPTSignIn) accept(ctx context.Context, client string, got tokens, email, warning *string) error {
	a := s.account
	d, err := a.discover(ctx)
	if err != nil {
		return err
	}
	var published struct {
		Keys []publishedKey `json:"keys"`
	}
	if err := a.get(ctx, d.Keys, &published); err != nil {
		return err
	}
	who, err := checkIDToken(got.ID, published.Keys, expected{issuer: a.issuer, client: client, nonce: s.nonce, now: time.Now()})
	if err != nil {
		return fmt.Errorf("ChatGPT's ID token can't be trusted, so nothing was stored: %w", err)
	}
	if !s.fresh && who.Subject != s.before.Subject {
		return domain.Hinted(changesAccounts, fmt.Errorf("you signed in with another ChatGPT account than %s, so nothing changed; %s", cmp.Or(s.before.Email, "the last one"), changesAccounts))
	}
	next := login{HostID: s.before.HostID, Issuer: a.issuer, ClientID: client, Subject: who.Subject, Email: who.Email}
	if !slices.Contains(strings.Fields(got.Scope), planScope) {
		next.PlanDeclined = true
		as := ""
		if who.Email != "" {
			as = " as " + who.Email
		}
		return errors.Join(fmt.Errorf("you are signed in to ChatGPT%s, but it didn't let Zest use your plan; sign in again and allow it, or use an API key", as), s.remember(ctx, next))
	}
	if got.Refresh == "" {
		return errors.New("ChatGPT's answer holds no refresh token, so nothing was stored")
	}
	var old login
	if err := a.update(ctx, func(l login) (login, bool, error) {
		old = l
		return got.into(next), true, nil
	}); err != nil {
		return err
	}
	*email = who.Email
	if old.signedIn() && old.ClientID != client {
		*warning = a.revokeWarning(ctx, old)
	}
	return nil
}

func (s *ChatGPTSignIn) remember(ctx context.Context, next login) error {
	return s.account.update(ctx, func(l login) (login, bool, error) {
		switch {
		case !l.signedIn():
			return next, true, nil
		case l.ClientID == next.ClientID:
			l.PlanDeclined = true
			return l, true, nil
		}
		return l, false, nil
	})
}

func (s *ChatGPTSignIn) refused(ctx context.Context, client string, got tokens, why error) error {
	if got.Refresh == "" || (s.before.signedIn() && client == s.before.ClientID) {
		return why
	}
	if err := s.account.revoke(ctx, client, got.Refresh); err != nil {
		return fmt.Errorf("%w; ChatGPT didn't confirm that this sign-in ended (%w); %s", why, err, disconnectHint)
	}
	return why
}
