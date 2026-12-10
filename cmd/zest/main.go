package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	go func() {
		interrupts := 0
		for range signals {
			interrupts++
			if interrupts > 1 {
				_, _ = fmt.Fprintln(stderr, "zest: interrupted")
				os.Exit(exitInterrupted)
			}
			cancel()
		}
	}()

	exitCode := exitSuccess
	root := newRootCommand(stdin, stdout, stderr, &exitCode)
	root.SetArgs(args)
	if err := root.ExecuteContext(ctx); err != nil {
		_, _ = fmt.Fprintf(stderr, "zest: %v\n", err)
		if exitCode != exitSuccess {
			return exitCode
		}
		return exitUsage
	}
	return exitCode
}
