package responses

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	ollamaLabel        = "Ollama"
	ollamaCallTimeout  = 10 * time.Second
	ollamaLoadLimit    = 5 * time.Minute
	ollamaVersionPath  = "/v1"
	ollamaPort         = "11434"
	ollamaTools        = "tools"
	ollamaVision       = "vision"
	ollamaThinking     = "thinking"
	ollamaLatest       = ":latest"
	ollamaArchitecture = "general.architecture"
	ollamaLengthSuffix = ".context_length"
	mostTokens         = 1_000_000_000
	enoughForCoding    = 64_000
	answerShare        = 4
	bytesPerGB         = 1e9
)

var Ollama = &Service{
	Name:           "ollama",
	Label:          ollamaLabel,
	DefaultBaseURL: "http://localhost:" + ollamaPort + ollamaVersionPath,
	BaseURLEnv:     "OLLAMA_HOST",
	Efforts:        allEfforts,
	Images:         gatewayImages,

	silence:            ollamaLoadLimit,
	systemInstructions: true,
	noToolChoice:       true,
	countsCuts:         true,
	readAddress:        ollamaAddress,
	checkAddress:       checkOllamaAddress,
	prepare:            ollamaModel,
	installed:          ollamaInstalled,
	shows:              ollamaShows,
	failureKind:        ollamaFailure,
	signIn:             "Ollama runs this model in its cloud and asks you to sign in: run `ollama signin`",
}

func ollamaAddress(host string) string {
	scheme, rest, named := strings.Cut(host, "://")
	if !named {
		scheme, rest = "http", host
	}
	rest, path, _ := strings.Cut(rest, "/")
	name, port, err := net.SplitHostPort(rest)
	if err != nil {
		name, port = strings.Trim(rest, "[]"), ""
	}
	if port == "" && !named {
		port = ollamaPort
	}
	if ip := net.ParseIP(name); name == "" || (ip != nil && ip.IsUnspecified()) {
		name = "127.0.0.1"
	}
	switch {
	case port != "":
		name = net.JoinHostPort(name, port)
	case strings.Contains(name, ":"):
		name = "[" + name + "]"
	}
	address := &url.URL{Scheme: scheme, Host: name, Path: strings.TrimSuffix(path, "/")}
	return strings.TrimSuffix(address.String(), ollamaVersionPath) + ollamaVersionPath
}

func checkOllamaAddress(base string) error {
	if err := checkBaseURL(base); err != nil {
		return err
	}
	if !strings.HasSuffix(strings.TrimSuffix(base, "/"), ollamaVersionPath) {
		return errors.New("it must end in " + ollamaVersionPath)
	}
	return nil
}

func ollamaFailure(e apiError) (domain.ErrorKind, bool) {
	return domain.ErrorModelUnavailable, strings.Contains(e.Message, "does not support tools")
}

var errOllamaOff = fmt.Errorf("%s isn't running", ollamaLabel)

type ollamaRefusal struct {
	status  int
	message string
}

func (e *ollamaRefusal) Error() string {
	return fmt.Sprintf("Ollama answered with status %d: %s", e.status, e.message)
}

func (a *Adapter) askOllama(ctx context.Context, path string, question, answer any) (err error) {
	method, body := http.MethodGet, io.Reader(nil)
	if question != nil {
		asked, err := json.Marshal(question)
		if err != nil {
			return fmt.Errorf("encoding the question for Ollama: %w", err)
		}
		method, body = http.MethodPost, bytes.NewReader(asked)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(a.base, ollamaVersionPath)+path, body)
	if err != nil {
		return fmt.Errorf("creating the request to Ollama: %w", err)
	}
	res, err := a.client.Do(req)
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return fmt.Errorf("%w at %s: open the Ollama app or run `ollama serve`", errOllamaOff, req.URL.Host)
	case err != nil && ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		return errors.New(ollamaLabel + " can't be reached: " + a.hideKeys(wire.ConnectionFailure(err)))
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing Ollama's answer: %w", cerr))
		}
	}()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxModelListBytes+1))
	switch {
	case err != nil:
		return cmp.Or(ctx.Err(), fmt.Errorf("reading Ollama's answer: %w", err))
	case res.StatusCode != http.StatusOK:
		refusal, read := readFailure(data)
		if !read {
			refusal.Message = http.StatusText(res.StatusCode)
		}
		return &ollamaRefusal{status: res.StatusCode, message: a.hideKeys(refusal.Message)}
	case len(data) > maxModelListBytes:
		return fmt.Errorf("the answer is larger than %d bytes", maxModelListBytes)
	}
	if err := json.Unmarshal(data, answer); err != nil {
		return errors.New(ollamaLabel + "'s answer can't be read: " + wire.JSONProblem(err))
	}
	return nil
}

type ollamaListed struct {
	Name         string   `json:"name"`
	Size         int64    `json:"size"`
	RemoteHost   string   `json:"remote_host"`
	Capabilities []string `json:"capabilities"`
}

func ollamaInstalled(ctx context.Context, a *Adapter) ([]ModelChoice, error) {
	ctx, cancel := context.WithTimeout(ctx, ollamaCallTimeout)
	defer cancel()
	var list struct {
		Models []ollamaListed `json:"models"`
	}
	if err := a.askOllama(ctx, "/api/tags", nil, &list); err != nil {
		return nil, err
	}
	slices.SortFunc(list.Models, func(a, b ollamaListed) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	var here, cloud []ModelChoice
	for _, m := range list.Models {
		switch {
		case len(m.Capabilities) > 0 && !slices.Contains(m.Capabilities, ollamaTools):
		case m.RemoteHost != "":
			cloud = append(cloud, ModelChoice{ID: m.Name, Name: m.Name, Strength: "Runs in Ollama's cloud: prompts leave this computer"})
		default:
			here = append(here, ModelChoice{ID: m.Name, Name: m.Name, Strength: fmt.Sprintf("Runs on this computer, %.1f GB", float64(m.Size)/bytesPerGB)})
		}
	}
	if len(here)+len(cloud) == 0 {
		return nil, fmt.Errorf("%s has no model that can use tools, which Zest needs: get one with `ollama pull` and its name", ollamaLabel)
	}
	return append(here, cloud...), nil
}

type ollamaShown struct {
	Capabilities []string       `json:"capabilities"`
	RemoteHost   string         `json:"remote_host"`
	Info         map[string]any `json:"model_info"`
}

func (s ollamaShown) longestContext() int64 {
	architecture, named := s.Info[ollamaArchitecture].(string)
	length, known := s.Info[architecture+ollamaLengthSuffix].(float64)
	if !named || !known || length <= 0 || length > mostTokens {
		return 0
	}
	return int64(length)
}

func ollamaShows(ctx context.Context, a *Adapter, model string) (Model, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, ollamaCallTimeout)
	defer cancel()
	var shown ollamaShown
	err := a.askOllama(ctx, "/api/show", map[string]string{"model": model}, &shown)
	if refusal, ok := errors.AsType[*ollamaRefusal](err); ok && refusal.status == http.StatusNotFound {
		return Model{}, false, nil
	}
	if err != nil {
		return Model{}, false, err
	}
	m := Model{
		ID:      model,
		window:  shown.longestContext(),
		tools:   slices.Contains(shown.Capabilities, ollamaTools),
		vision:  slices.Contains(shown.Capabilities, ollamaVision),
		noGIF:   true,
		pricing: pricing{known: shown.RemoteHost == ""},
	}
	m.longest = m.window / answerShare
	if slices.Contains(shown.Capabilities, ollamaThinking) {
		m.efforts = allEfforts
	}
	return m, true, nil
}

func ollamaModel(ctx context.Context, a *Adapter, model string) (Model, *domain.ProviderError) {
	m, found, err := ollamaShows(ctx, a, model)
	runsHere := m.pricing.known
	switch {
	case err != nil:
		return Model{}, a.ollamaProblem(ctx, err)
	case !found:
		return Model{}, &domain.ProviderError{Kind: domain.ErrorModelUnavailable, Message: fmt.Sprintf("%s has no model %s: get it with `ollama pull %s`", ollamaLabel, model, model)}
	case !m.tools || !runsHere:
		return m, nil
	}
	longest := m.window
	if m.window, err = a.loadedContext(ctx, model); err != nil {
		return Model{}, a.ollamaProblem(ctx, err)
	}
	m.longest = m.window / answerShare
	if m.window < enoughForCoding {
		advice := fmt.Sprintf("set OLLAMA_CONTEXT_LENGTH=%d and restart Ollama, or raise it in the app's settings", enoughForCoding)
		if longest > 0 && longest < enoughForCoding {
			advice = fmt.Sprintf("this model takes at most %d, another one may take more", longest)
		}
		m.tight = fmt.Sprintf("%s runs %s with %d tokens of context, too few for coding: %s", ollamaLabel, model, m.window, advice)
	}
	return m, nil
}

func (a *Adapter) ollamaProblem(ctx context.Context, err error) *domain.ProviderError {
	if ctx.Err() != nil {
		return &domain.ProviderError{Kind: domain.ErrorCancelled, Message: "cancelled while Ollama loaded the model"}
	}
	pe := &domain.ProviderError{Kind: domain.ErrorTransport, Message: err.Error()}
	if refusal, ok := errors.AsType[*ollamaRefusal](err); ok {
		pe.Kind, pe.Status, pe.Message = domain.ErrorServer, refusal.status, refusal.message
	}
	if pe.Status == http.StatusUnauthorized {
		pe.Kind, pe.Message = domain.ErrorAuthentication, a.service.signIn
	}
	return pe
}

func (a *Adapter) loadedContext(ctx context.Context, model string) (int64, error) {
	length, err := a.ollamaContext(ctx, model)
	if err != nil || length > 0 {
		return length, err
	}
	loading, cancel := context.WithTimeout(ctx, ollamaLoadLimit)
	defer cancel()
	if err := a.askOllama(loading, "/api/generate", map[string]any{"model": model, "stream": false}, &struct{}{}); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return 0, fmt.Errorf("%s didn't finish loading %s within %s", ollamaLabel, model, ollamaLoadLimit)
		}
		return 0, err
	}
	length, err = a.ollamaContext(ctx, model)
	if err == nil && length == 0 {
		return 0, fmt.Errorf("%s doesn't say how much context %s has; Zest needs a newer Ollama", ollamaLabel, model)
	}
	return length, err
}

func (a *Adapter) ollamaContext(ctx context.Context, model string) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, ollamaCallTimeout)
	defer cancel()
	var running struct {
		Models []struct {
			Name    string `json:"name"`
			Context int64  `json:"context_length"`
		} `json:"models"`
	}
	if err := a.askOllama(ctx, "/api/ps", nil, &running); err != nil {
		return 0, err
	}
	for _, m := range running.Models {
		if strings.TrimSuffix(m.Name, ollamaLatest) == strings.TrimSuffix(model, ollamaLatest) {
			return m.Context, nil
		}
	}
	return 0, nil
}
