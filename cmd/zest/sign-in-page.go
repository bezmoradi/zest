package main

import (
	"fmt"
	"io"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/browserlogin"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

const signInWait = 5 * time.Minute

type signInPage struct {
	service   string
	env       []string
	stdout    io.Writer
	stderr    io.Writer
	sanitizer contracts.Sanitizer
	browser   *browserlogin.Browser
}

func (p *signInPage) print(address string) error {
	text := fmt.Sprintf("To sign in to %s, open this address; Zest tries to open it in your browser and waits up to %.0f minutes:\n%s\n", p.service, signInWait.Minutes(), p.sanitizer.Sanitize(address))
	_, err := io.WriteString(p.stdout, text)
	return err
}

func (p *signInPage) show(address string) error {
	if err := p.print(address); err != nil {
		return err
	}
	browser, err := browserlogin.Open(address, p.env)
	if err != nil {
		return printNotice(p.stderr, fmt.Sprintf("couldn't open a browser (%s); open the address yourself", p.sanitizer.Sanitize(err.Error())))
	}
	p.browser = browser
	return nil
}

func (p *signInPage) reportBrowser() error {
	if p.browser == nil {
		return nil
	}
	if err := p.browser.Failure(); err != nil {
		return printNotice(p.stderr, p.sanitizer.Sanitize(err.Error()))
	}
	return nil
}
