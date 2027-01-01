package main

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	inStream   = "stream"
	modelLists = "model lists"
	signIns    = "sign-ins"

	beforeRepeated = 279
	longName       = 700
)

type planRefusal struct {
	code     string
	status   int
	inStream bool
	left     int
}

func readPlanError(text string) (*planRefusal, error) {
	if text == "" {
		return nil, nil
	}
	parts := strings.Split(text, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return nil, errPlanError
	}
	refusal := &planRefusal{code: parts[0], left: -1}
	if parts[1] == inStream {
		refusal.inStream = true
	} else {
		status, err := strconv.Atoi(parts[1])
		if err != nil {
			return nil, errPlanError
		}
		refusal.status = status
	}
	if len(parts) == 3 {
		times, err := strconv.Atoi(parts[2])
		if err != nil {
			return nil, errPlanError
		}
		refusal.left = times
	}
	return refusal, nil
}

func (f *fake) discovery(w http.ResponseWriter, _ *http.Request) {
	issuer, revoke := f.origin, f.origin+revokePath
	if f.failing("discovery-issuer") {
		issuer = "https://elsewhere.example"
	}
	if f.failing("discovery-revoke") {
		revoke = "https://elsewhere.example/revoke"
	}
	answer(w, http.StatusOK, map[string]any{"issuer": issuer, "jwks_uri": f.origin + jwksPath, "revocation_endpoint": revoke, "authorization_endpoint": f.origin + "/api/accounts/authorize", "token_endpoint": f.origin + tokenPath})
}

func (f *fake) keys(w http.ResponseWriter, _ *http.Request) {
	if f.failing("keys-huge") {
		if _, err := io.CopyN(w, zeros{}, maxBody); err != nil {
			return
		}
		return
	}
	public := f.signing.PublicKey
	answer(w, http.StatusOK, map[string]any{"keys": []any{map[string]any{"kty": "RSA", "use": "sig", "alg": "RS256", "kid": "proctor", "n": encoded(public.N.Bytes()), "e": encoded(big.NewInt(int64(public.E)).Bytes())}}})
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = '0'
	}
	return len(p), nil
}

func encoded(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

func (f *fake) authorize(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := r.URL.Query()
	client := q.Get("client_id")
	facts := map[string]string{
		"client_id": client, "agent_name_hint": q.Get("agent_name_hint"), "host": q.Get("ext_agent_host_id"), "id_token_hint": yes(q.Has("id_token_hint")),
		"login_hint": q.Get("login_hint"), "method": q.Get("code_challenge_method"), "nonce": yes(q.Get("nonce") != ""), "resource": strings.TrimPrefix(q.Get("resource"), f.origin), "scope": q.Get("scope"), "type": q.Get("response_type"),
	}
	if q.Has("prompt") {
		facts["prompt"] = q.Get("prompt")
	}
	f.note("authorize", facts)
	f.allowed = f.allowed || q.Get("prompt") == "consent"
	callback, state := q.Get("redirect_uri"), q.Get("state")
	f.refuseWithoutState(callback)
	if f.failing("denied") {
		back(w, r, callback, url.Values{"error": {"access_denied"}, "state": {state}})
		return
	}
	values := url.Values{"state": {state}}
	account := f.account
	if client == dynamic {
		f.accounts++
		account = f.accounts
		client = fmt.Sprintf("oaiapp_%d", account)
		values.Set("client_id", client)
	}
	switch {
	case f.failing("no-client-id"):
		values.Del("client_id")
	case f.failing("wrong-state"):
		values.Set("state", "another")
	case f.failing("other-client-id") && q.Get("login_hint") != "":
		values.Set("client_id", "oaiapp_other")
	}
	if f.failing("other-account") && q.Get("login_hint") != "" {
		account += 10
	}
	f.issued++
	code := fmt.Sprintf("proctor-plan-code-%d", f.issued)
	f.codes[code] = grant{challenge: q.Get("code_challenge"), redirect: callback, nonce: q.Get("nonce"), client: client, account: account}
	values.Set("code", code)
	back(w, r, callback, values)
}

func refuse(w http.ResponseWriter, code string) {
	answer(w, http.StatusBadRequest, map[string]any{"error": code, "error_description": "The fake refused it"})
}

func (f *fake) token(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := r.ParseForm(); err != nil {
		refuse(w, "invalid_request")
		return
	}
	facts := map[string]string{"client_id": r.PostForm.Get("client_id"), "resource": strings.TrimPrefix(r.PostForm.Get("resource"), f.origin)}
	if r.PostForm.Get("grant_type") == "refresh_token" {
		facts["scope"] = yes(r.PostForm.Has("scope"))
		facts["token"] = r.PostForm.Get("refresh_token")
		f.note("refresh", facts)
		f.renew(w, r)
		return
	}
	known, found := f.codes[r.PostForm.Get("code")]
	delete(f.codes, r.PostForm.Get("code"))
	ok := found && r.PostForm.Get("grant_type") == "authorization_code" && known.client == r.PostForm.Get("client_id") && known.redirect == r.PostForm.Get("redirect_uri") && proven(known.challenge, r.PostForm.Get("code_verifier"))
	facts["proven"] = yes(ok)
	f.note("exchange", facts)
	if f.silent("exchange-silent", r) {
		return
	}
	if !ok || f.failing("exchange-refused") {
		refuse(w, "invalid_grant")
		return
	}
	if f.failing("exchange-repeats") {
		refuse(w, "code used: "+r.PostForm.Get("code")+" "+r.PostForm.Get("code_verifier"))
		return
	}
	f.client, f.account, f.nonce = known.client, known.account, known.nonce
	f.counts[signIns]++
	f.issue(w)
}

func (f *fake) renew(w http.ResponseWriter, r *http.Request) {
	form := r.PostForm
	if f.silent("refresh-silent", r) {
		return
	}
	time.Sleep(f.refreshPause)
	for _, kind := range f.fails {
		if code, named := strings.CutPrefix(kind, "refresh:"); named {
			refuse(w, code)
			return
		}
	}
	switch {
	case f.failing("refresh-repeats"):
		refuse(w, "bad token "+form.Get("refresh_token"))
	case f.failing("refresh-repeats-late"):
		refuse(w, strings.Repeat("x", beforeRepeated)+" "+form.Get("refresh_token"))
	case f.failing("refresh-down") || f.failingFirst("refresh-down-once"):
		answer(w, http.StatusServiceUnavailable, map[string]any{"error": "temporarily_unavailable"})
	case f.refresh == "" || form.Get("client_id") != f.client:
		refuse(w, "invalid_grant")
	case form.Get("refresh_token") != f.refresh:
		refuse(w, "refresh_token_reused")
	default:
		f.issue(w)
	}
}

func (f *fake) issue(w http.ResponseWriter) {
	f.issued++
	f.access, f.refresh = fmt.Sprintf("%s%d", accessStart, f.issued), fmt.Sprintf("%s%d", refreshStart, f.issued)
	f.expires = time.Now().Add(f.tokenLife)
	scope := "openid profile email offline_access resource.invoke " + planScope
	if f.failing("short-scope") || f.failing("declined") && !f.allowed {
		scope = "openid profile email offline_access"
	}
	id, err := f.idToken()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	answer(w, http.StatusOK, map[string]any{"access_token": f.access, "refresh_token": f.refresh, "id_token": id, "token_type": "Bearer", "expires_in": int(f.tokenLife.Seconds()), "scope": scope})
}

func (f *fake) idToken() (string, error) {
	now := time.Now()
	email := f.email
	if f.account > 1 {
		email = fmt.Sprintf("other%d@example.com", f.account)
	}
	head := map[string]any{"alg": "RS256", "kid": "proctor", "typ": "JWT"}
	claims := map[string]any{"iss": f.origin, "aud": f.client, "sub": fmt.Sprintf("user-%d", f.account), "email": email, "nonce": f.nonce, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()}
	key := f.signing
	switch {
	case f.failing("wrong-nonce"):
		claims["nonce"] = "another"
	case f.failing("wrong-audience"):
		claims["aud"] = "oaiapp_other"
	case f.failing("wrong-issuer"):
		claims["iss"] = "https://elsewhere.example"
	case f.failing("expired-id"):
		claims["exp"] = now.Add(-time.Hour).Unix()
	case f.failing("no-algorithm"):
		head["alg"] = "none"
	case f.failing("bad-signature"):
		key = f.stranger
	}
	first, err := json.Marshal(head)
	if err != nil {
		return "", err
	}
	second, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	text := encoded(first) + "." + encoded(second)
	sum := sha256.Sum256([]byte(text))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return text + "." + encoded(signature), nil
}

func (f *fake) revoke(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := r.ParseForm(); err != nil {
		refuse(w, "invalid_request")
		return
	}
	f.note("revoke", map[string]string{"client_id": r.PostForm.Get("client_id"), "hint": r.PostForm.Get("token_type_hint"), "token": r.PostForm.Get("token")})
	if f.silent("revoke-silent", r) {
		return
	}
	if f.failing("revoke-down") {
		answer(w, http.StatusServiceUnavailable, map[string]any{"error": "temporarily_unavailable"})
		return
	}
	if r.PostForm.Get("token") == f.refresh {
		f.refresh, f.access = "", ""
	}
	w.WriteHeader(http.StatusOK)
}

func (f *fake) admits(w http.ResponseWriter, r *http.Request) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	valid := bearer(r) == f.access && time.Now().Before(f.expires)
	f.note("api", map[string]string{"path": r.URL.Path, "valid": yes(valid)})
	if !valid {
		answer(w, http.StatusUnauthorized, map[string]any{"detail": "The access token isn't valid"})
	}
	return valid
}

func (f *fake) refusesSearch() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counts["no-search"]++
	f.note("search refused", nil)
	return f.counts["no-search"] <= mostSearchRefusals
}

func (f *fake) spoilsLaterList(w http.ResponseWriter, r *http.Request) bool {
	f.mu.Lock()
	later := f.counts[modelLists] > 1
	f.mu.Unlock()
	switch {
	case !later:
		return false
	case f.failing("later-lists-refused"):
		answer(w, http.StatusUnauthorized, map[string]any{"detail": "Unauthorized"})
	case f.failing("later-lists-invalid"):
		planRefused(w, http.StatusBadRequest, "no_such_rule", "")
	case f.failing("later-lists-unreadable"):
		name := bearer(r) + strings.Repeat("x", longName) + "THE-END"
		if _, err := fmt.Fprintf(w, `{"models":[{%q:1,%q:2}]}`, name, name); err != nil {
			f.note("list not sent", nil)
		}
	default:
		return false
	}
	return true
}

func onPlan(r *http.Request) bool {
	return strings.HasPrefix(bearer(r), accessStart)
}

func (f *fake) models(w http.ResponseWriter, r *http.Request) {
	if !onPlan(r) {
		f.proxy().ServeHTTP(w, r)
		return
	}
	if !f.admits(w, r) {
		return
	}
	f.mu.Lock()
	f.counts[modelLists]++
	unanswered := f.counts[modelLists] > 1 && f.silent("models-silent-later", r)
	defaultGone := f.failing("no-default-model") || f.failing("no-default-model-later") && f.counts[signIns] > 1
	f.mu.Unlock()
	if unanswered {
		return
	}
	if f.failing("models-refused") {
		planRefused(w, http.StatusForbidden, "subscription_sharing_user_not_eligible", "")
		return
	}
	if f.spoilsLaterList(w, r) {
		return
	}
	models := []any{
		map[string]any{"slug": "gpt-6.2-sol", "display_name": "GPT-6.2 Sol", "visibility": "list"},
		map[string]any{"slug": "gpt-6-plan", "display_name": "GPT-6 Plan", "visibility": "list"},
		map[string]any{"slug": "gpt-6-inner", "display_name": "GPT-6 Inner", "visibility": "hide"},
	}
	if defaultGone {
		models = append(models[1:], map[string]any{"slug": "gpt-6-alt", "display_name": "GPT-6 Alt", "visibility": "list"})
	}
	answer(w, http.StatusOK, map[string]any{"models": models})
}

var refusedFields = []string{"background", "conversation", "max_output_tokens", "max_tool_calls", "metadata", "moderation", "multi_agent", "prompt", "prompt_cache_retention", "safety_identifier", "temperature", "top_logprobs", "top_p", "truncation", "user", "previous_response_id"}

func planProblem(data []byte) string {
	var body map[string]any
	if err := json.Unmarshal(data, &body); err != nil {
		return "body"
	}
	for _, name := range refusedFields {
		if _, set := body[name]; set {
			return name
		}
	}
	if body["store"] != false {
		return "store"
	}
	if body["stream"] != true {
		return "stream"
	}
	input, isList := body["input"].([]any)
	if !isList {
		return "input"
	}
	for _, item := range input {
		if fields, ok := item.(map[string]any); ok && fields["role"] == "system" {
			return "input"
		}
	}
	tools, areList := body["tools"].([]any)
	if body["tools"] != nil && !areList || slices.ContainsFunc(tools, func(tool any) bool {
		fields, ok := tool.(map[string]any)
		return !ok || (fields["type"] != "namespace" && fields["type"] != "web_search")
	}) {
		return "tools"
	}
	return ""
}

func planRefused(w http.ResponseWriter, status int, code, param string) {
	answer(w, status, map[string]any{"error": map[string]any{"code": code, "type": "invalid_request_error", "message": "The fake plan refused it", "param": param}})
}

func (f *fake) responses(w http.ResponseWriter, r *http.Request) {
	if !onPlan(r) {
		f.proxy().ServeHTTP(w, r)
		return
	}
	if !f.admits(w, r) {
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if f.failing("no-search") && bytes.Contains(data, []byte(`{"type":"web_search"}`)) && f.refusesSearch() {
		planRefused(w, http.StatusBadRequest, "subscription_sharing_unsupported_capability", "tools")
		return
	}
	if param := planProblem(data); param != "" {
		planRefused(w, http.StatusBadRequest, "subscription_sharing_unsupported_capability", param)
		return
	}
	f.mu.Lock()
	refusal := f.refusal
	refused := refusal != nil && refusal.left != 0
	if refused {
		refusal.left--
	}
	f.mu.Unlock()
	switch {
	case refused && refusal.inStream:
		w.Header().Set("Content-Type", "text/event-stream")
		say(w, fmt.Sprintf("event: response.failed\ndata: {\"type\":\"response.failed\",\"response\":{\"status\":\"failed\",\"error\":{\"code\":%q,\"message\":\"The fake plan refused it\"}}}\n\n", refusal.code))
	case refused:
		planRefused(w, refusal.status, refusal.code, "")
	default:
		r.Body = io.NopCloser(bytes.NewReader(data))
		f.proxy().ServeHTTP(w, r)
	}
}
