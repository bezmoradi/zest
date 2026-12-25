package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	usage       = "usage: zest-login-fake --home FOLDER --upstream URL [--config TEXT] [--fail KIND,...] [--token-life SECONDS] [--refresh-pause MILLISECONDS] [--plan-error CODE:STATUS[:TIMES]] [--email ADDRESS] [--life DURATION]"
	longestLife = 4 * time.Minute
	headerWait  = 10 * time.Second
	exitUsage   = 64
	logName     = "fake.log"
	configName  = "config.toml"
	ownAddress  = "FAKE"
	private     = 0o600
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "zest-login-fake: %v\n", err)
		os.Exit(1)
	}
}

func run() (err error) {
	home := flag.String("home", "", "")
	upstream := flag.String("upstream", "", "")
	config := flag.String("config", "", "")
	fail := flag.String("fail", "", "")
	tokenLife := flag.Int("token-life", 3600, "")
	refreshPause := flag.Int("refresh-pause", 0, "")
	planError := flag.String("plan-error", "", "")
	email := flag.String("email", "person@example.com", "")
	life := flag.Duration("life", longestLife, "")
	flag.Usage = func() { fmt.Fprintln(os.Stderr, usage) }
	flag.Parse()
	target, perr := url.Parse(*upstream)
	if flag.NArg() > 0 || *home == "" || perr != nil || target.Host == "" || *life > longestLife {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(exitUsage)
	}
	refusal, err := readPlanError(*planError)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*home, 0o700); err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(*home, logName), os.O_CREATE|os.O_WRONLY|os.O_APPEND, private)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, log.Close()) }()
	socket, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	origin := "http://" + socket.Addr().String()
	f, err := newFake(origin, &url.URL{Scheme: target.Scheme, Host: target.Host}, log)
	if err != nil {
		return err
	}
	f.fails = strings.Split(*fail, ",")
	f.tokenLife = time.Duration(*tokenLife) * time.Second
	f.refreshPause = time.Duration(*refreshPause) * time.Millisecond
	f.refusal, f.email = refusal, *email
	if *config != "" {
		text := strings.ReplaceAll(strings.ReplaceAll(*config, `\n`, "\n"), ownAddress, origin)
		if err := os.WriteFile(filepath.Join(*home, configName), []byte("schema_version = 1\n"+text+"\n"), private); err != nil {
			return err
		}
	}
	server := &http.Server{Handler: f.routes(), ReadHeaderTimeout: headerWait}
	served := make(chan error, 1)
	go func() { served <- server.Serve(socket) }()
	fmt.Printf("listening on %s\n", origin)
	stop, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	ended, release := context.WithTimeout(stop, *life)
	defer release()
	select {
	case err := <-served:
		return err
	case <-ended.Done():
		return server.Close()
	}
}
