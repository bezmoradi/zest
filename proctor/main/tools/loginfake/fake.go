package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	keyBits = 2048
	maxBody = 8 << 20

	mostSearchRefusals = 10
	keyPath            = "/openrouter/v1/auth/keys"
	accessStart        = "proctor-plan-access-"
	refreshStart       = "proctor-plan-refresh-"
	keyStart           = "proctor-openrouter-login-key-"
	dynamic            = "dynamic_agent_client"
	planScope          = "chatgpt.tokens.use.direct"
	tokenPath          = "/api/accounts/oauth/token"
	revokePath         = "/api/accounts/oauth/revoke"
	jwksPath           = "/.well-known/jwks.json"
)

type grant struct {
	challenge string
	redirect  string
	nonce     string
	client    string
	account   int
}

type fake struct {
	origin       string
	upstream     *url.URL
	fails        []string
	tokenLife    time.Duration
	refreshPause time.Duration
	refusal      *planRefusal
	email        string
	signing      *rsa.PrivateKey
	stranger     *rsa.PrivateKey

	mu       sync.Mutex
	log      *os.File
	codes    map[string]grant
	issued   int
	accounts int
	allowed  bool
	refresh  string
	access   string
	expires  time.Time
	client   string
	account  int
	nonce    string
	counts   map[string]int
}

func newFake(origin string, upstream *url.URL, log *os.File) (*fake, error) {
	signing, err := rsa.GenerateKey(rand.Reader, keyBits)
	if err != nil {
		return nil, err
	}
	stranger, err := rsa.GenerateKey(rand.Reader, keyBits)
	if err != nil {
		return nil, err
	}
	return &fake{origin: origin, upstream: upstream, signing: signing, stranger: stranger, log: log, codes: map[string]grant{}, counts: map[string]int{}}, nil
}

func (f *fake) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /auth", f.keyPage)
	mux.HandleFunc("POST "+keyPath, f.keyExchange)
	mux.HandleFunc("GET /.well-known/openid-configuration", f.discovery)
	mux.HandleFunc("GET "+jwksPath, f.keys)
	mux.HandleFunc("GET /api/accounts/authorize", f.authorize)
	mux.HandleFunc("POST "+tokenPath, f.token)
	mux.HandleFunc("POST "+revokePath, f.revoke)
	mux.HandleFunc("GET /v1/models", f.models)
	mux.HandleFunc("POST /v1/responses", f.responses)
	mux.Handle("/", f.proxy())
	return mux
}

func (f *fake) proxy() http.Handler {
	return &httputil.ReverseProxy{FlushInterval: -1, Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(f.upstream) }}
}

func (f *fake) failing(kind string) bool {
	return slices.Contains(f.fails, kind)
}

func (f *fake) failingFirst(kind string) bool {
	f.counts[kind]++
	return f.failing(kind) && f.counts[kind] == 1
}

func (f *fake) silent(kind string, r *http.Request) bool {
	if !f.failing(kind) {
		return false
	}
	f.mu.Unlock()
	<-r.Context().Done()
	f.mu.Lock()
	return true
}

func (f *fake) note(what string, facts map[string]string) {
	var line strings.Builder
	line.WriteString(what)
	for _, name := range slices.Sorted(maps.Keys(facts)) {
		line.WriteString(" " + name + "=" + strconv.Quote(facts[name]))
	}
	if _, err := fmt.Fprintln(f.log, line.String()); err != nil {
		fmt.Fprintf(os.Stderr, "zest-login-fake: %v\n", err)
	}
}

func answer(w http.ResponseWriter, status int, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write(data); err != nil {
		fmt.Fprintf(os.Stderr, "zest-login-fake: %v\n", err)
	}
}

func say(w io.Writer, text string) {
	if _, err := io.WriteString(w, text); err != nil {
		fmt.Fprintf(os.Stderr, "zest-login-fake: %v\n", err)
	}
}

func yes(ok bool) string {
	if ok {
		return "yes"
	}
	return "no"
}

func proven(challenge, verifier string) bool {
	sum := sha256.Sum256([]byte(verifier))
	return challenge != "" && base64.RawURLEncoding.EncodeToString(sum[:]) == challenge
}

func back(w http.ResponseWriter, r *http.Request, callback string, values url.Values) {
	http.Redirect(w, r, callback+"?"+values.Encode(), http.StatusFound)
}

func (f *fake) refuseWithoutState(callback string) {
	if !f.failing("refusal-without-state") {
		return
	}
	for range 2 {
		status := "none"
		resp, err := http.Get(callback + "?" + url.Values{"error": {"access_denied"}, "error_description": {"call +1 555 0100"}}.Encode())
		if err == nil {
			status = strconv.Itoa(resp.StatusCode)
			err = resp.Body.Close()
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "zest-login-fake: %v\n", err)
		}
		f.note("refused without a state", map[string]string{"status": status})
	}
}

func (f *fake) keyPage(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := r.URL.Query()
	callback := q.Get("callback_url")
	f.note("key page", map[string]string{"callback": yes(callback != ""), "label": q.Get("key_label"), "method": q.Get("code_challenge_method"), "state": yes(q.Get("state") != "")})
	f.refuseWithoutState(callback)
	f.issued++
	code := fmt.Sprintf("proctor-key-code-%d", f.issued)
	f.codes[code] = grant{challenge: q.Get("code_challenge")}
	switch {
	case callback == "":
		say(w, "your code: "+code+"\n")
	case f.failing("denied"):
		back(w, r, callback, url.Values{"error": {"access_denied"}, "error_description": {"The user said no"}, "state": {q.Get("state")}})
	case f.failing("wrong-state"):
		back(w, r, callback, url.Values{"code": {code}, "state": {"another"}})
	default:
		back(w, r, callback, url.Values{"code": {code}, "state": {q.Get("state")}})
	}
}

func (f *fake) keyExchange(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var body struct {
		Code     string `json:"code"`
		Verifier string `json:"code_verifier"`
		Method   string `json:"code_challenge_method"`
	}
	err := json.UnmarshalRead(io.LimitReader(r.Body, maxBody), &body)
	known, found := f.codes[body.Code]
	delete(f.codes, body.Code)
	ok := err == nil && found && body.Method == "S256" && proven(known.challenge, body.Verifier)
	f.note("key exchange", map[string]string{"proven": yes(ok)})
	if f.silent("exchange-silent", r) {
		return
	}
	switch {
	case !ok || f.failing("exchange-refused"):
		answer(w, http.StatusForbidden, map[string]any{"error": map[string]any{"code": 403, "message": "Invalid code or code_verifier"}})
	case f.failing("exchange-repeats"):
		answer(w, http.StatusForbidden, map[string]any{"error": map[string]any{"code": 403, "message": "code used: " + body.Code + " " + body.Verifier}})
	case f.failing("exchange-empty"):
		answer(w, http.StatusOK, map[string]any{})
	default:
		answer(w, http.StatusOK, map[string]any{"key": keyStart + "1"})
	}
}

func bearer(r *http.Request) string {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return token
}

var errPlanError = errors.New("--plan-error takes CODE:STATUS or CODE:STATUS:TIMES")
