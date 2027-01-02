package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
)

const (
	plainProxyName = "HTTP_PROXY"
	seenPath       = "/seen"
)

var redirects = map[string]string{"/redirect/": "http://", "/redirect-ftp/": "ftp://"}

type sites struct {
	mu          sync.Mutex
	connections int
	seen        []string
}

func newSites() func(net.Conn) error {
	s := &sites{}
	return s.answer
}

func (s *sites) opened() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.connections++
	return s.connections
}

func (s *sites) asked(host, path string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if path != seenPath {
		s.seen = append(s.seen, host+path)
	}
	return strings.Join(s.seen, " ")
}

func (s *sites) answer(conn net.Conn) error {
	connection := s.opened()
	requests := bufio.NewReader(conn)
	for number := 1; ; number++ {
		req, err := http.ReadRequest(requests)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := io.Copy(io.Discard, req.Body); err != nil {
			return err
		}
		seen := s.asked(req.Host, req.URL.Path)
		status, location := redirected(req.URL.Path)
		if location != "" {
			location = "Location: " + location + "\r\n"
		}
		if req.URL.Path == seenPath {
			seen = "X-Seen: " + seen + "\r\n"
		} else {
			seen = ""
		}
		header := fmt.Sprintf("Content-Length: 0\r\nX-Connection: %d\r\nX-Request: %d\r\nX-Site: %s\r\n%s%s", connection, number, req.Host, location, seen)
		if _, err := io.WriteString(conn, "HTTP/1.1 "+status+"\r\n"+header+"\r\n"); err != nil {
			return err
		}
	}
}

func redirected(path string) (status, location string) {
	for prefix, scheme := range redirects {
		if next, found := strings.CutPrefix(path, prefix); found {
			return "302 Found", scheme + next
		}
	}
	return "200 OK", ""
}
