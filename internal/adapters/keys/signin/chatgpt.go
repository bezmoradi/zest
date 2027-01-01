package signin

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/privatefile"
	"github.com/bezmoradi/zest/internal/core/keys/domain"
	"github.com/bezmoradi/zest/internal/core/keys/ports"
)

const (
	ChatGPTSource = "chatgpt"
	ChatGPTName   = "ChatGPT"

	realAPIHost   = "api.openai.com"
	realIssuer    = "https://auth.openai.com"
	discoveryPath = "/.well-known/openid-configuration"
	tokenPath     = "/api/accounts/oauth/token"

	renewBefore    = 5 * time.Minute
	renewTimeout   = 8 * time.Second
	stepTimeout    = 20 * time.Second
	defaultLife    = time.Hour
	attempts       = 3
	firstPause     = 500 * time.Millisecond
	signInAgain    = "; `zest key login` signs in again"
	disconnectHint = "you can disconnect Zest in ChatGPT's settings"
)

var finalRefusals = []string{"invalid_grant", "invalid_refresh_token", "token_expired", "refresh_token_expired", "refresh_token_invalidated", "refresh_token_reused"}

type ChatGPT struct {
	file     *privatefile.File
	issuer   string
	resource string
	client   *Client
}

var _ ports.KeyStore = (*ChatGPT)(nil)

func NewChatGPT(dir, baseURL string) (*ChatGPT, error) {
	base, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("the base URL of OpenAI can't be used: %w", err)
	}
	issuer := base.Scheme + "://" + base.Host
	if strings.EqualFold(base.Hostname(), realAPIHost) {
		issuer = realIssuer
	}
	return &ChatGPT{file: newFile(dir), issuer: issuer, resource: strings.TrimSuffix(baseURL, "/"), client: NewClient(ChatGPTName)}, nil
}

func (a *ChatGPT) AtOpenAI() bool {
	return a.issuer == realIssuer
}

func (a *ChatGPT) Source() string {
	return ChatGPTSource
}

func (a *ChatGPT) Describe() string {
	return "the ChatGPT sign-in in " + a.file.Path()
}

type ChatGPTStatus struct {
	Email    string
	SignedIn bool
}

func (a *ChatGPT) Status() (ChatGPTStatus, error) {
	l, err := a.read()
	if err != nil {
		return ChatGPTStatus{}, err
	}
	return ChatGPTStatus{Email: l.Email, SignedIn: l.registered(a.issuer) && l.signedIn()}, nil
}

func (a *ChatGPT) Tokens() ([]string, error) {
	l, err := a.read()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc([]string{l.AccessToken, l.RefreshToken}, func(token string) bool { return token == "" }), nil
}

func (a *ChatGPT) usable(l login) error {
	switch {
	case !l.signedIn():
		return domain.Missing("no ChatGPT account is signed in")
	case l.Issuer != a.issuer:
		return domain.Refused(fmt.Sprintf("the saved ChatGPT sign-in is from %s and is never sent anywhere else, but base_url names %s", l.Issuer, a.resource))
	}
	return nil
}

func (a *ChatGPT) Check() error {
	l, err := a.read()
	if err != nil {
		return refusedFile(err)
	}
	return a.usable(l)
}

func refusedFile(err error) error {
	if _, refused := errors.AsType[*privatefile.RefusedError](err); refused {
		return domain.Refused(err.Error())
	}
	return err
}

func (a *ChatGPT) Load(ctx context.Context) (domain.Key, error) {
	l, err := a.read()
	if err != nil {
		return domain.Key{}, refusedFile(err)
	}
	if err := a.usable(l); err != nil {
		return domain.Key{}, err
	}
	if time.Until(l.Expires) > renewBefore {
		return domain.NewKey(l.AccessToken)
	}
	renewed, err := a.renewed(ctx, l.Expires)
	if temporary, ok := errors.AsType[*temporaryError](err); ok {
		if time.Now().Before(l.Expires) {
			return domain.NewKey(l.AccessToken)
		}
		return domain.Key{}, fmt.Errorf("renewing the ChatGPT sign-in failed for now, and the sign-in is kept: %w", temporary)
	}
	if err != nil {
		return domain.Key{}, err
	}
	return domain.NewKey(renewed.AccessToken)
}

type temporaryError struct{ err error }

func (e *temporaryError) Error() string { return e.err.Error() }

func (e *temporaryError) Unwrap() error { return e.err }

func (a *ChatGPT) renewed(ctx context.Context, expires time.Time) (login, error) {
	pause := firstPause
	for attempt := 1; ; attempt++ {
		l, err := a.renew(ctx)
		if _, temporary := errors.AsType[*temporaryError](err); !temporary || attempt == attempts || time.Now().Before(expires) {
			return l, err
		}
		select {
		case <-ctx.Done():
			return login{}, ctx.Err()
		case <-time.After(pause):
			pause *= 2
		}
	}
}

func (a *ChatGPT) renew(ctx context.Context) (login, error) {
	var current login
	var refused error
	locked := false
	err := a.update(ctx, func(l login) (login, bool, error) {
		locked = true
		if err := a.usable(l); err != nil {
			return l, false, err
		}
		if time.Until(l.Expires) > renewBefore {
			current = l
			return l, false, nil
		}
		send, stop := context.WithTimeout(context.WithoutCancel(ctx), renewTimeout)
		defer stop()
		got, err := a.token(send, url.Values{"grant_type": {"refresh_token"}, "client_id": {l.ClientID}, "refresh_token": {l.RefreshToken}, "resource": {a.resource}})
		if final, ok := errors.AsType[*finalError](err); ok {
			refused = domain.Missing("the ChatGPT sign-in has ended (" + final.code + ")" + signInAgain)
			return l.withoutTokens(), true, nil
		}
		if err != nil {
			return l, false, err
		}
		if got.Refresh == "" {
			got.Refresh = l.RefreshToken
		}
		current = got.into(l)
		return current, true, nil
	})
	if err != nil && !locked && ctx.Err() == nil {
		return login{}, &temporaryError{err: err}
	}
	if err := errors.Join(refused, err); err != nil {
		return login{}, err
	}
	return current, nil
}

type tokens struct {
	Access  string  `json:"access_token"`
	Refresh string  `json:"refresh_token"`
	ID      string  `json:"id_token"`
	Life    float64 `json:"expires_in"`
	Scope   string  `json:"scope"`
}

func (t tokens) into(l login) login {
	life := time.Duration(t.Life * float64(time.Second))
	if t.Life <= 0 || t.Life > (30*24*time.Hour).Seconds() {
		life = defaultLife
	}
	l.AccessToken, l.RefreshToken, l.Expires = t.Access, t.Refresh, time.Now().Add(life).UTC()
	return l
}

type finalError struct{ code string }

func (e *finalError) Error() string { return "ChatGPT refused it: " + e.code }

func (a *ChatGPT) token(ctx context.Context, form url.Values) (tokens, error) {
	answer, err := a.client.PostForm(ctx, a.issuer+tokenPath, form)
	if err != nil {
		return tokens{}, &temporaryError{err: err}
	}
	if answer.Status != http.StatusOK {
		return tokens{}, tokenRefusal(answer, form)
	}
	var got tokens
	if err := json.Unmarshal(answer.Body, &got); err != nil || got.Access == "" {
		return tokens{}, &temporaryError{err: errors.New("ChatGPT's answer holds no token")}
	}
	if _, err := domain.NewKey(got.Access); err != nil {
		return tokens{}, &temporaryError{err: errors.New("ChatGPT's answer holds a token Zest can't send")}
	}
	return got, nil
}

func tokenRefusal(answer Answer, sent url.Values) error {
	code := refusalCode(answer.Body)
	reason := quotable(code, sent.Get("refresh_token"), sent.Get("code"), sent.Get("code_verifier"))
	switch {
	case slices.Contains(finalRefusals, code):
		return &finalError{code: code}
	case answer.Status >= http.StatusInternalServerError || answer.Status == http.StatusTooManyRequests || answer.Status == http.StatusRequestTimeout:
		return &temporaryError{err: fmt.Errorf("ChatGPT's sign-in answered with status %d", answer.Status)}
	case reason != "":
		return fmt.Errorf("ChatGPT refused the sign-in: %s", reason)
	}
	return fmt.Errorf("ChatGPT refused the sign-in with status %d", answer.Status)
}

func refusalCode(body []byte) string {
	var plain struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &plain) == nil {
		return plain.Error
	}
	var nested struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &nested) == nil {
		return nested.Error.Code
	}
	return ""
}

type discovered struct {
	Issuer string `json:"issuer"`
	Keys   string `json:"jwks_uri"`
	Revoke string `json:"revocation_endpoint"`
}

func (a *ChatGPT) discover(ctx context.Context) (discovered, error) {
	var d discovered
	if err := a.get(ctx, a.issuer+discoveryPath, &d); err != nil {
		return discovered{}, err
	}
	if d.Issuer != a.issuer || !a.isOwn(d.Keys) || !a.isOwn(d.Revoke) {
		return discovered{}, fmt.Errorf("the sign-in description at %s names another server, so Zest doesn't use it", a.issuer)
	}
	return d, nil
}

func (a *ChatGPT) isOwn(address string) bool {
	return strings.HasPrefix(address, a.issuer+"/")
}

func (a *ChatGPT) get(ctx context.Context, address string, into any) error {
	answer, err := a.client.Get(ctx, address)
	if err != nil {
		return err
	}
	if answer.Status != http.StatusOK {
		return fmt.Errorf("ChatGPT's sign-in answered with status %d", answer.Status)
	}
	if err := json.Unmarshal(answer.Body, into); err != nil {
		return errors.New("an answer of ChatGPT's sign-in isn't valid JSON")
	}
	return nil
}

func (a *ChatGPT) SignOut(ctx context.Context) (was ChatGPTStatus, warning string, err error) {
	err = a.update(ctx, func(l login) (login, bool, error) {
		if !l.signedIn() {
			return l, false, nil
		}
		limited, stop := context.WithTimeout(ctx, renewTimeout)
		defer stop()
		was, warning = ChatGPTStatus{Email: l.Email, SignedIn: true}, a.revokeWarning(limited, l)
		return l.withoutTokens(), true, nil
	})
	if err != nil {
		return ChatGPTStatus{}, "", errors.Join(err, notCleared(warning))
	}
	return was, warning, nil
}

func notCleared(warning string) error {
	if warning == "" {
		return nil
	}
	return errors.New(warning)
}

func (a *ChatGPT) revokeWarning(ctx context.Context, ended login) string {
	if ended.Issuer != a.issuer {
		return fmt.Sprintf("%s wasn't asked to end the sign-in, since base_url names another server; %s", ended.Issuer, disconnectHint)
	}
	if err := a.revoke(ctx, ended.ClientID, ended.RefreshToken); err != nil {
		return fmt.Sprintf("ChatGPT didn't confirm that the sign-in ended (%s); %s", err, disconnectHint)
	}
	return ""
}

func (a *ChatGPT) revoke(ctx context.Context, clientID, token string) error {
	pause := firstPause
	for attempt := 1; ; attempt++ {
		again, err := a.revokeOnce(ctx, clientID, token)
		if err == nil || !again || attempt == attempts {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(pause):
			pause *= 2
		}
	}
}

func (a *ChatGPT) revokeOnce(ctx context.Context, clientID, token string) (again bool, err error) {
	ctx, stop := context.WithTimeout(ctx, renewTimeout)
	defer stop()
	d, err := a.discover(ctx)
	if err != nil {
		return true, err
	}
	answer, err := a.client.PostForm(ctx, d.Revoke, url.Values{"token": {token}, "token_type_hint": {"refresh_token"}, "client_id": {clientID}})
	if err != nil {
		return true, err
	}
	if answer.Status != http.StatusOK {
		return answer.Status >= http.StatusInternalServerError, fmt.Errorf("it answered with status %d", answer.Status)
	}
	return false, nil
}
