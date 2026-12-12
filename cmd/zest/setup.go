package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/configs"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	keydomain "github.com/bezmoradi/zest/internal/core/keys/domain"
	keyservices "github.com/bezmoradi/zest/internal/core/keys/services"
)

const (
	setupOffer     = "No API key is set up yet. Run setup now? [Y/n] "
	maxAnswerBytes = 1024
	modelKey       = "model.id"
	costKey        = "agent.max_run_cost_usd"
	modelDefault   = "the model's default"
)

var (
	errSetupStopped = errors.New("setup stopped: what it already wrote stays, and nothing more was written")
	effortLevels    = []string{"low", "medium", "high"}
)

func newSetupCommand(exitCode *int, load configLoader, sources func() configs.Sources) *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Set up the API key, model, spending limit and effort",
		Long:  "zest setup asks, on the terminal, for the API key (hidden, as zest key set reads\nit), the default model, the spending limit per run in dollars and the effort\nlevel, and writes each answer you change. Enter keeps what is set now. Ctrl+C\nstops it; what it already wrote stays.",
		Args:  noKeyArgs("zest setup takes no arguments: it asks its questions on the terminal"),
		RunE: func(cmd *cobra.Command, _ []string) (err error) {
			cfg, err := load()
			if err != nil {
				*exitCode = agentdomain.ExitUsage
				return err
			}
			term, err := openTerminal(cmd.Context())
			if err != nil {
				*exitCode = agentdomain.ExitUsage
				return usageError{"zest setup asks its questions on a terminal, and there is none here; run it in a terminal"}
			}
			defer func() {
				if cerr := term.close(); cerr != nil {
					*exitCode = agentdomain.ExitError
					err = errors.Join(err, cerr)
				}
			}()
			code, err := runSetup(term, cfg, sources())
			*exitCode = code
			return err
		},
	}
}

func offerSetup(ctx context.Context, configFile string, cfg configs.Config) (_ configs.Config, code int, err error) {
	sources := newKeySources(cfg)
	if _, err := keyservices.Writer(sources.configured, sources.writers()); err != nil {
		return cfg, agentdomain.ExitSuccess, nil
	}
	if _, err := sources.selectStore(ctx, cfg); !errors.Is(err, keydomain.ErrKeyMissing) {
		return cfg, agentdomain.ExitSuccess, nil
	}
	term, err := openTerminal(ctx)
	if err != nil {
		return cfg, agentdomain.ExitSuccess, nil
	}
	defer func() {
		if cerr := term.close(); cerr != nil {
			code = agentdomain.ExitError
			err = errors.Join(err, cerr)
		}
	}()
	yes, err := term.confirm(setupOffer, true)
	if errors.Is(err, errSetupStopped) {
		return cfg, agentdomain.ExitInterrupted, err
	}
	if err != nil {
		return cfg, agentdomain.ExitError, err
	}
	if !yes {
		return cfg, agentdomain.ExitSuccess, nil
	}
	if code, err := runSetup(term, cfg, configSources(configFile)); err != nil {
		return cfg, code, err
	}
	fresh, err := loadConfig(configFile)
	if err != nil {
		return cfg, agentdomain.ExitUsage, err
	}
	return fresh, agentdomain.ExitSuccess, nil
}

type setupTerminal struct {
	ctx context.Context
	tty *os.File
	err error
}

func openTerminal(ctx context.Context) (*setupTerminal, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	return &setupTerminal{ctx: ctx, tty: tty}, nil
}

func (t *setupTerminal) close() error {
	if err := t.tty.Close(); err != nil {
		return fmt.Errorf("closing the terminal: %w", err)
	}
	return nil
}

func (t *setupTerminal) say(format string, args ...any) {
	if _, err := fmt.Fprintf(t.tty, format, args...); err != nil && t.err == nil {
		t.err = err
	}
}

func (t *setupTerminal) ask(prompt string) (answer string, err error) {
	fd := int(t.tty.Fd())
	saved, err := unix.IoctlGetTermios(fd, getTermios)
	if err != nil {
		return "", fmt.Errorf("reading the terminal's settings: %w", err)
	}
	cooked := *saved
	cooked.Lflag |= unix.ECHO | unix.ICANON | unix.ISIG
	if err := unix.IoctlSetTermios(fd, setTermios, &cooked); err != nil {
		return "", fmt.Errorf("setting up the terminal: %w", err)
	}
	defer func() {
		if rerr := unix.IoctlSetTermios(fd, setTermios, saved); rerr != nil {
			err = errors.Join(err, fmt.Errorf("restoring the terminal's settings: %w", rerr))
		}
	}()
	if _, err := io.WriteString(t.tty, prompt); err != nil {
		return "", err
	}
	lines := make(chan keyLine, 1)
	go func() {
		text, err := bufio.NewReaderSize(t.tty, maxAnswerBytes).ReadString('\n')
		lines <- keyLine{text: text, err: err}
	}()
	select {
	case <-t.ctx.Done():
		if _, err := io.WriteString(t.tty, "\n"); err != nil {
			return "", errors.Join(errSetupStopped, err)
		}
		return "", errSetupStopped
	case line := <-lines:
		if errors.Is(line.err, io.EOF) {
			if _, err := io.WriteString(t.tty, "\n"); err != nil {
				return "", err
			}
			return strings.TrimSpace(line.text), io.EOF
		}
		if line.err != nil {
			return "", fmt.Errorf("reading the answer: %w", line.err)
		}
		return strings.TrimSpace(line.text), nil
	}
}

func (t *setupTerminal) confirm(prompt string, byDefault bool) (bool, error) {
	for {
		answer, err := t.ask(prompt)
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		switch strings.ToLower(answer) {
		case "":
			return byDefault, nil
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		}
		t.say("Answer y or n.\n")
	}
}

type setupRun struct {
	term      *setupTerminal
	cfg       configs.Config
	src       configs.Sources
	sanitizer contracts.Sanitizer
	summary   []string
}

func runSetup(term *setupTerminal, cfg configs.Config, src configs.Sources) (int, error) {
	s := &setupRun{term: term, cfg: cfg, src: src, sanitizer: newSanitizer()}
	for _, step := range []func() error{s.key, s.model, s.limit, s.effort} {
		err := step()
		if errors.Is(err, errSetupStopped) {
			return agentdomain.ExitInterrupted, err
		}
		if err != nil {
			return configWriteExit(err), fmt.Errorf("%s; %w", s.sanitizer.Reveal(err.Error()), errSetupStopped)
		}
	}
	term.say("\nSetup is done.\n")
	for _, line := range s.summary {
		term.say("  %s\n", line)
	}
	term.say("The config file is %s. Change these later with zest config set <key> <value>, /model save in a session, or zest setup again.\n\n", s.sanitizer.Reveal(cfg.Paths.UserConfig()))
	if term.err != nil {
		return agentdomain.ExitError, fmt.Errorf("writing to the terminal: %w", term.err)
	}
	return agentdomain.ExitSuccess, nil
}

func (s *setupRun) note(format string, args ...any) {
	s.summary = append(s.summary, fmt.Sprintf(format, args...))
}

func (s *setupRun) key() error {
	sources := newKeySources(s.cfg)
	writer, writerErr := keyservices.Writer(sources.configured, sources.writers())
	store, err := sources.selectStore(s.term.ctx, s.cfg)
	switch {
	case err == nil:
		from := s.sanitizer.Reveal(store.Describe())
		s.term.say("The API key comes from %s.\n", from)
		if writerErr != nil {
			s.term.say("%s, so setup leaves it as it is.\n", s.sanitizer.Reveal(writerErr.Error()))
			s.note("API key: kept, from %s", from)
			return nil
		}
		replace, err := s.term.confirm("Replace it? [y/N] ", false)
		if err != nil {
			return err
		}
		if !replace {
			s.note("API key: kept, from %s", from)
			return nil
		}
	case errors.Is(err, keydomain.ErrKeyMissing):
		s.term.say("No API key is set up yet.\n")
	default:
		s.term.say("The API key can't be used: %s\n", s.sanitizer.Reveal(err.Error()))
	}
	if writerErr != nil {
		s.term.say("%s, so setup leaves the key to you.\n", s.sanitizer.Reveal(writerErr.Error()))
		s.note("API key: none stored; %s", s.sanitizer.Reveal(writerErr.Error()))
		return nil
	}
	value, err := readHidden(s.term.ctx, s.term.tty, keyPrompt)
	if errors.Is(err, errKeyInterrupted) {
		return errSetupStopped
	}
	if err != nil {
		return fmt.Errorf("reading the key: %w", err)
	}
	if value == "" {
		s.term.say("No key was entered, so none was stored; zest key set stores one later.\n")
		s.note("API key: none stored")
		return nil
	}
	key, err := keydomain.NewKey(value)
	if err != nil {
		s.term.say("%s, so it was not stored; zest key set stores one later.\n", err)
		s.note("API key: none stored")
		return nil
	}
	if err := writer.Save(s.term.ctx, key); err != nil {
		return err
	}
	where := s.sanitizer.Reveal(writer.Describe())
	s.term.say("Stored the API key in %s.\n", where)
	s.note("API key: stored in %s", where)
	return nil
}

func (s *setupRun) model() error {
	wiring, ok := providerWirings[s.cfg.Provider]
	if !ok || wiring.models == nil {
		return nil
	}
	choices := wiring.models()
	current := s.sanitizer.Reveal(s.cfg.Model)
	s.term.say("\nDefault model for new sessions:\n")
	numbers := make([]string, len(choices))
	for i, c := range choices {
		numbers[i] = strconv.Itoa(i + 1)
		s.term.say("  %d. %s (%s): %s; %s\n", i+1, c.name, c.id, c.strength, c.price)
	}
	which := strings.Join(numbers[:len(numbers)-1], ", ") + " or " + numbers[len(numbers)-1]
	for {
		answer, err := s.term.ask(fmt.Sprintf("Default model: %s; Enter keeps %s: ", which, current))
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if answer == "" {
			s.note("%s = %s (kept)", modelKey, configs.Quote(current))
			return nil
		}
		n, convErr := strconv.Atoi(answer)
		if convErr != nil || n < 1 || n > len(choices) {
			s.term.say("Answer %s, or press Enter to keep %s.\n", which, current)
			continue
		}
		id := choices[n-1].id
		if id == s.cfg.Model {
			s.note("%s = %s (kept)", modelKey, configs.Quote(id))
			return nil
		}
		change, err := configs.SetValue(s.src, modelKey, id)
		if err != nil {
			return err
		}
		s.note("%s = %s", modelKey, change.Literal)
		return nil
	}
}

func (s *setupRun) limit() error {
	current := configs.FormatUSD(s.cfg.MaxRunCostMicroUSD)
	s.term.say("\n")
	for {
		answer, err := s.term.ask(fmt.Sprintf("Spending limit per run, in US dollars; 0 means no limit. Enter keeps %s: ", current))
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if answer == "" {
			s.note("%s = %s (%s)", costKey, current, costNote(current, "kept"))
			return nil
		}
		change, err := configs.SetValue(s.src, costKey, answer)
		if retryable(err) {
			s.term.say("%s\n", s.sanitizer.Reveal(err.Error()))
			continue
		}
		if err != nil {
			return err
		}
		if note := costNote(change.Literal, ""); note != "" {
			s.note("%s = %s (%s)", costKey, change.Literal, note)
		} else {
			s.note("%s = %s", costKey, change.Literal)
		}
		return nil
	}
}

func costNote(value, kept string) string {
	if f, err := strconv.ParseFloat(value, 64); err == nil && f == 0 {
		if kept == "" {
			return "no limit"
		}
		return kept + "; no limit"
	}
	return kept
}

func (s *setupRun) effort() error {
	key := "provider." + s.cfg.Provider + ".effort"
	current := modelDefault
	if s.cfg.Effort != "" {
		current = s.sanitizer.Reveal(s.cfg.Effort)
	}
	s.term.say("\n")
	for {
		answer, err := s.term.ask(fmt.Sprintf("Effort level: %s, or default for the model's own default. Enter keeps %s: ", strings.Join(effortLevels, ", "), current))
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		answer = strings.ToLower(answer)
		switch {
		case answer == "" || answer == s.cfg.Effort || (answer == "default" && s.cfg.Effort == ""):
			s.noteEffort(key, s.cfg.Effort, " (kept)")
			return nil
		case answer == "default":
			if _, err := configs.UnsetValue(s.src, key); err != nil {
				return err
			}
			s.noteEffort(key, "", "")
			return nil
		case slices.Contains(effortLevels, answer):
			if _, err := configs.SetValue(s.src, key, answer); err != nil {
				return err
			}
			s.noteEffort(key, answer, "")
			return nil
		}
		s.term.say("Answer %s or default, or press Enter to keep %s.\n", strings.Join(effortLevels, ", "), current)
	}
}

func (s *setupRun) noteEffort(key, level, suffix string) {
	if level == "" {
		s.note("%s unset: the model's own default%s", key, suffix)
		return
	}
	s.note("%s = %s%s", key, configs.Quote(level), suffix)
}

func retryable(err error) bool {
	_, isValue := errors.AsType[*configs.ValueError](err)
	_, isConfig := errors.AsType[*configs.UserConfigError](err)
	return isValue || isConfig
}
