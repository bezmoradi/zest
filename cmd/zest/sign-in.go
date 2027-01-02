package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"sync"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/browserlogin"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/providers/responses"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

func signInWayOf(cfg configs.Config, src configs.Sources) *tui.SignIn {
	if cfg.Provider != responses.OpenAI.Name {
		return nil
	}
	return chatGPTWay(cfg, src)
}

func noBrowserHere() bool {
	return os.Getenv("BROWSER") == "" && (os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "")
}

func browserAnswer(ctx context.Context, cfg configs.Config, service, path string, screen tui.SignInScreen, address func(redirect string) string) (_ url.Values, err error) {
	listener, err := browserlogin.Listen(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		pageErr, cerr := listener.Close()
		if pageErr != nil {
			screen.Note(pageErr.Error())
		}
		err = errors.Join(err, cerr)
	}()
	wait, stop := context.WithTimeout(ctx, signInWait)
	defer stop()
	values, err := listener.Ask(wait, address(listener.RedirectURL()), browserlogin.Screen{
		Show: func(address string) error {
			screen.Show(address)
			return nil
		},
		Note: screen.Note,
	}, commandEnv(cfg))
	if ended := browserlogin.Ended(wait, service); err != nil && ended != nil {
		return nil, ended
	}
	if err != nil {
		return nil, err
	}
	return values, browserlogin.Refusal(values)
}

type commandScreen struct {
	page signInPage
	mu   sync.Mutex
	errs []error
}

func (c *commandScreen) keep(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.errs = append(c.errs, err)
	}
}

func (c *commandScreen) problem() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return errors.Join(c.errs...)
}

func (c *commandScreen) note(text string) {
	c.keep(printNotice(c.page.stderr, c.page.sanitizer.Sanitize(text)))
}

func (c *commandScreen) screen() tui.SignInScreen {
	return tui.SignInScreen{
		Show: func(address string) { c.keep(c.page.print(address)) },
		Note: c.note,
	}
}

func loginKey(ctx context.Context, stdout, stderr io.Writer, exitCode *int, load configLoader, src configs.Sources, another bool) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	way := signInWayOf(cfg, src)
	if way == nil {
		return usageError{providerLabel(cfg.Provider) + " has no browser sign-in; `zest key set` stores an API key"}
	}
	run := way.Run
	if another {
		run = way.Another
	}
	*exitCode = agentdomain.ExitError
	if err := configs.MakePrivateIfPresent(cfg.Paths.Config); err != nil {
		return err
	}
	command := &commandScreen{page: signInPage{service: way.Service, stdout: stdout, stderr: stderr, sanitizer: newSanitizer()}}
	result, err := run(ctx, command.screen())
	if err = errors.Join(err, command.problem()); err != nil {
		if ctx.Err() != nil {
			*exitCode = agentdomain.ExitInterrupted
		}
		return err
	}
	*exitCode = agentdomain.ExitSuccess
	if err := printPlanLogin(stdout, way.Service, result); err != nil {
		return err
	}
	return printSavedWarnings(stderr, newSanitizer(), src, modelKey)
}

func printPlanLogin(stdout io.Writer, service string, result tui.SignedIn) error {
	sanitizer := newSanitizer()
	text := fmt.Sprintf("Signed in to %s%s.\n", service, sanitizer.Reveal(result.Account.As()))
	if !strings.Contains(result.Note, planNotice) {
		text += "Zest uses your ChatGPT plan.\n"
	}
	if result.ModelSaved {
		text += fmt.Sprintf("model.id is now %s, a model of the plan.\n", sanitizer.Reveal(result.Model))
	}
	if result.Note != "" {
		text += sanitizer.Sanitize(result.Note) + "\n"
	}
	_, err := io.WriteString(stdout, text)
	return err
}

func logoutKey(ctx context.Context, stdout io.Writer, exitCode *int, load configLoader) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	if cfg.Provider != responses.OpenAI.Name {
		return usageError{providerLabel(cfg.Provider) + " has no browser sign-in; `zest key rm` deletes the stored API key"}
	}
	said, err := signOutOfPlan(ctx, cfg)
	if err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	_, err = fmt.Fprintf(stdout, "%s.\n%s", strings.ToUpper(said[:1])+newSanitizer().Sanitize(said[1:]), planReminder(cfg))
	return err
}

func signInOffer(cfg configs.Config) string {
	if signInWayOf(cfg, configSources(cfg.Paths.File)) == nil {
		return ""
	}
	return ", or a browser sign-in (`zest key login`)"
}
