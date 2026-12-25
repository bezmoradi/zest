package browserlogin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

const (
	headerWait   = 10 * time.Second
	shutdownWait = 5 * time.Second
	answeredPage = "Zest has your answer; you can close this tab.\n"
)

type answer struct {
	values url.Values
	page   chan error
}

type Listener struct {
	redirect string
	server   *http.Server
	answers  chan answer
	stopped  chan error
	mu       sync.Mutex
	pages    []chan error
}

func Listen(path string) (*Listener, error) {
	socket, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listening for the browser's answer: %w", err)
	}
	l := &Listener{
		redirect: "http://" + socket.Addr().String() + path,
		answers:  make(chan answer, 1),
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

func (l *Listener) Ask(ctx context.Context, address string, show func(address string) error) (url.Values, error) {
	if problem := addressProblem(address); problem != "" {
		return nil, fmt.Errorf("the server's sign-in address %s, so Zest won't open it", problem)
	}
	if err := show(address); err != nil {
		return nil, err
	}
	select {
	case got := <-l.answers:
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

func (l *Listener) take(w http.ResponseWriter, r *http.Request) {
	got := answer{values: r.URL.Query(), page: make(chan error, 1)}
	select {
	case l.answers <- got:
	default:
		http.Error(w, "Zest already has an answer for this sign-in.", http.StatusConflict)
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

func addressProblem(address string) string {
	u, err := url.Parse(address)
	switch {
	case err != nil || u.Host == "":
		return "isn't a web address"
	case u.Scheme == "https":
		return ""
	case u.Scheme == "http":
		if ip := net.ParseIP(u.Hostname()); (ip != nil && ip.IsLoopback()) || u.Hostname() == "localhost" {
			return ""
		}
	}
	return "isn't https, or http on this machine"
}
