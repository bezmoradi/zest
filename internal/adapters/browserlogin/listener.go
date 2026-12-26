package browserlogin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"
)

const (
	headerWait   = 10 * time.Second
	shutdownWait = 5 * time.Second
	answeredPage = "Zest has your answer; you can close this tab.\n"
	strayPage    = "This refusal holds no state, so Zest can't tell whether it answers the sign-in it is waiting for, and still waits. If it does, stop the sign-in in Zest."
	strayNote    = "a refusal arrived without this sign-in's state, so Zest can't tell whether it is yours and still waits; if you refused, stop the sign-in"
)

type answer struct {
	values url.Values
	page   chan error
}

type Screen struct {
	Show func(address string) error
	Note func(text string)
}

type question struct {
	states  []string
	answers chan answer
	stray   func()
}

type Listener struct {
	redirect string
	server   *http.Server
	stopped  chan error
	mu       sync.Mutex
	open     *question
	pages    []chan error
}

func Listen(path string) (*Listener, error) {
	socket, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listening for the browser's answer: %w", err)
	}
	l := &Listener{
		redirect: "http://" + socket.Addr().String() + path,
		stopped:  make(chan error, 1),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+path, l.take)
	l.server = &http.Server{Handler: mux, ReadHeaderTimeout: headerWait}
	go func() { l.stopped <- l.server.Serve(socket) }()
	return l, nil
}

func (l *Listener) RedirectURL() string {
	return l.redirect
}

func (l *Listener) Ask(ctx context.Context, address string, screen Screen, env []string) (url.Values, error) {
	target, problem := signInAddress(address)
	if problem != "" {
		return nil, fmt.Errorf("the server's sign-in address %s, so Zest won't open it", problem)
	}
	states := slices.DeleteFunc(target.Query()["state"], func(state string) bool { return state == "" })
	if len(states) == 0 {
		return nil, errors.New("the server's sign-in address holds no state, so Zest couldn't tell its answer from another page's and won't open it")
	}
	if err := screen.Show(address); err != nil {
		return nil, err
	}
	asked := &question{states: states, answers: make(chan answer, 1), stray: sync.OnceFunc(func() { screen.Note(strayNote) })}
	l.setOpen(asked)
	defer l.setOpen(nil)
	open, stop := context.WithCancel(ctx)
	noted := openBrowser(open, address, env, screen.Note)
	defer func() {
		stop()
		<-noted
	}()
	select {
	case got := <-asked.answers:
		l.mu.Lock()
		defer l.mu.Unlock()
		l.pages = append(l.pages, got.page)
		return got.values, nil
	case err := <-l.stopped:
		return nil, fmt.Errorf("waiting for the browser's answer: %w", err)
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting for the browser's answer: %w", ctx.Err())
	}
}

func (l *Listener) Close() (pageErr, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownWait)
	defer cancel()
	if serr := l.server.Shutdown(ctx); serr != nil {
		if cerr := l.server.Close(); cerr != nil {
			err = fmt.Errorf("stopping the listener for the browser's answer: %w", errors.Join(serr, cerr))
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, page := range l.pages {
		select {
		case failed := <-page:
			pageErr = errors.Join(pageErr, failed)
		default:
		}
	}
	return pageErr, err
}

func (l *Listener) setOpen(asked *question) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.open = asked
}

func (l *Listener) accept(got answer) (refusal string, status int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open == nil {
		return "Zest isn't waiting for an answer to a sign-in.", http.StatusConflict
	}
	state := got.values.Get("state")
	if state == "" && got.values.Get("error") != "" {
		l.open.stray()
		return strayPage, http.StatusForbidden
	}
	if !slices.Contains(l.open.states, state) {
		return "This isn't an answer to the sign-in Zest is waiting for.", http.StatusForbidden
	}
	l.open.answers <- got
	l.open = nil
	return "", http.StatusOK
}

func (l *Listener) take(w http.ResponseWriter, r *http.Request) {
	got := answer{values: r.URL.Query(), page: make(chan error, 1)}
	if refusal, status := l.accept(got); refusal != "" {
		http.Error(w, refusal, status)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	var pageErr error
	if _, err := io.WriteString(w, answeredPage); err != nil {
		pageErr = fmt.Errorf("the browser didn't get Zest's page saying it has the answer: %w", err)
	}
	got.page <- pageErr
}

func Refusal(values url.Values) error {
	if problem := values.Get("error"); problem != "" {
		return fmt.Errorf("the server refused the sign-in: %s %s", problem, values.Get("error_description"))
	}
	if values.Get("code") == "" {
		return errors.New("the browser came back without a sign-in code")
	}
	return nil
}

func Ended(ctx context.Context, service string) error {
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return fmt.Errorf("signing in to %s was stopped", service)
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("signing in to %s ended: no answer came back from the browser in time", service)
	}
	return nil
}

func signInAddress(address string) (_ *url.URL, problem string) {
	u, err := url.Parse(address)
	switch {
	case err != nil || u.Host == "":
		return nil, "isn't a web address"
	case u.Scheme == "https":
		return u, ""
	case u.Scheme == "http":
		if ip := net.ParseIP(u.Hostname()); (ip != nil && ip.IsLoopback()) || u.Hostname() == "localhost" {
			return u, ""
		}
	}
	return nil, "isn't https, or http on this machine"
}
