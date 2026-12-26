package main

import (
	"fmt"
	"io"
	"time"

	"github.com/bezmoradi/zest/internal/core/contracts"
)

const signInWait = 5 * time.Minute

type signInPage struct {
	service   string
	stdout    io.Writer
	stderr    io.Writer
	sanitizer contracts.Sanitizer
}

func (p *signInPage) print(address string) error {
	text := fmt.Sprintf("To sign in to %s, open this address; Zest tries to open it in your browser and waits up to %.0f minutes:\n%s\n", p.service, signInWait.Minutes(), p.sanitizer.Sanitize(address))
	_, err := io.WriteString(p.stdout, text)
	return err
}
