package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/configs"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	keydomain "github.com/bezmoradi/zest/internal/core/keys/domain"
)

const (
	keyPrompt    = "API key (input is hidden): "
	maxKeyLength = 4096
)

var errKeyInterrupted = errors.New("interrupted; nothing was stored")

func newKeyCommand(stdout, stderr io.Writer, exitCode *int, load configLoader, sources func() configs.Sources) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "key",
		Short: "Store, check or remove the API key",
		Long:  "Zest reads the API key from the provider's own key file, a private plain-text\nfile in Zest's config folder, if that file exists, else from the provider's\nvariable:\n\n" + keyTable() + "\n\nkey_source in the config file makes it use only the source it names: \"file\",\n\"env\", or \"keychain\", the system keychain (the macOS Keychain, or a Secret\nService such as GNOME Keyring on Linux), which Zest uses only when named.\nzest key set and zest key rm work on the current provider's key file, or on its\nkeychain entry with key_source = \"keychain\".\nAny program running as you can read the key file, the keychain entry, and Zest's\nown environment, including a command you approve or one that autopilot runs.",
		Args:  subcommandArgs("zest key takes set, login, logout, status or rm"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "set",
		Short: "Store the API key, read without echo",
		Args:  exactArgs(0, "zest key set takes no arguments: it reads the key from the terminal, so the key stays out of your shell history and the process list"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return setKey(cmd.Context(), stdout, stderr, exitCode, load)
		},
	})
	var another bool
	login := &cobra.Command{
		Use:   "login",
		Short: "Sign in with your browser instead of typing an API key",
		Long:  "zest key login signs in to the current provider with your browser and stores\nwhat Zest gets there.\n\nWith OpenAI, you sign in to ChatGPT, and Zest uses your ChatGPT plan instead of\nan API key until you change provider.openai.key_source. That needs a browser on\nthis computer.\n\nWith OpenRouter, Zest gets an API key of its own, stored like one that\nzest key set stores. Over SSH, OpenRouter shows a code to paste here.",
		Args:  exactArgs(0, "zest key login takes no arguments: it signs in to the provider that provider.name names"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return loginKey(cmd.Context(), stdout, stderr, exitCode, load, sources(), another)
		},
	}
	login.Flags().BoolVar(&another, "another-account", false, "sign in with another ChatGPT account and replace the saved one")
	cmd.AddCommand(login)
	cmd.AddCommand(&cobra.Command{
		Use:   "logout",
		Short: "Sign out of the account zest key login signed in to",
		Args:  exactArgs(0, "zest key logout takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return logoutKey(cmd.Context(), stdout, exitCode, load, sources())
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "status",
		Short: "Say where the API key comes from",
		Args:  exactArgs(0, "zest key status takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return keyStatus(cmd.Context(), stdout, exitCode, load)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "rm",
		Short: "Delete the stored API key",
		Args:  exactArgs(0, "zest key rm takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return removeKey(cmd.Context(), stdout, exitCode, load)
		},
	})
	return cmd
}

func setKey(ctx context.Context, stdout, stderr io.Writer, exitCode *int, load configLoader) (err error) {
	cfg, err := load()
	if err != nil {
		return err
	}
	sources := newKeySources(cfg)
	writer, err := sources.writer()
	if err != nil {
		return usageError{err.Error()}
	}
	if err := configs.MakePrivateIfPresent(cfg.Paths.Config); err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	tty, err := openTerminal("zest key set reads the key from a terminal", "")
	if err != nil {
		return err
	}
	defer func() {
		if cerr := tty.Close(); cerr != nil {
			*exitCode = agentdomain.ExitError
			err = errors.Join(err, fmt.Errorf("closing the terminal: %w", cerr))
		}
	}()
	value, err := readHidden(ctx, tty, keyPrompt)
	if errors.Is(err, errKeyInterrupted) {
		*exitCode = agentdomain.ExitInterrupted
		return err
	}
	if err != nil {
		*exitCode = agentdomain.ExitError
		return fmt.Errorf("reading the key: %w; nothing was stored", err)
	}
	if value == "" {
		return usageError{"no key was entered, so nothing was stored"}
	}
	key, err := keydomain.NewKey(value)
	if err != nil {
		return usageError{err.Error() + ", so nothing was stored"}
	}
	if err := writer.Save(ctx, key); err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	if _, err := fmt.Fprintf(stdout, "Stored the API key in %s.\n%s", writer.Describe(), planReminder(cfg)); err != nil {
		return err
	}
	if !agentdomain.ShortKey(value) {
		return nil
	}
	return printNotice(stderr, fmt.Sprintf("the key is only %s long; check that you pasted all of it", agentdomain.CountOf(utf8.RuneCountInString(value), "character", "characters")))
}

type keyLine struct {
	text string
	err  error
}

func readHidden(ctx context.Context, tty *os.File, prompt string) (value string, err error) {
	fd := int(tty.Fd())
	saved, err := unix.IoctlGetTermios(fd, getTermios)
	if err != nil {
		return "", fmt.Errorf("reading the terminal's settings: %w", err)
	}
	hidden := *saved
	hidden.Lflag &^= unix.ECHO
	hidden.Lflag |= unix.ICANON | unix.ISIG
	for _, key := range suspendKeys {
		hidden.Cc[key] = noControlKey
	}
	if err := unix.IoctlSetTermios(fd, setTermiosFlush, &hidden); err != nil {
		return "", fmt.Errorf("turning off the terminal's echo: %w", err)
	}
	defer func() {
		if rerr := unix.IoctlSetTermios(fd, setTermios, saved); rerr != nil {
			err = errors.Join(err, fmt.Errorf("turning the terminal's echo back on: %w", rerr))
		}
	}()
	if _, err := io.WriteString(tty, prompt); err != nil {
		return "", err
	}
	lines := make(chan keyLine, 1)
	go func() {
		defer restoreTerminalOnPanic()
		text, err := bufio.NewReaderSize(tty, maxKeyLength).ReadString('\n')
		if errors.Is(err, io.EOF) {
			err = nil
		}
		lines <- keyLine{text: text, err: err}
	}()
	select {
	case <-ctx.Done():
		if _, err := io.WriteString(tty, "\n"); err != nil {
			return "", errors.Join(errKeyInterrupted, err)
		}
		return "", errKeyInterrupted
	case line := <-lines:
		if _, err := io.WriteString(tty, "\n"); err != nil {
			return "", err
		}
		if line.err != nil {
			return "", line.err
		}
		if len(line.text) > maxKeyLength {
			return "", fmt.Errorf("the answer is longer than %d bytes", maxKeyLength)
		}
		return strings.TrimSpace(withoutSuspendKeys(line.text, saved)), nil
	}
}

func withoutSuspendKeys(text string, settings *unix.Termios) string {
	for _, key := range suspendKeys {
		if typed := settings.Cc[key]; typed != noControlKey {
			text = strings.ReplaceAll(text, string([]byte{typed}), "")
		}
	}
	return text
}

func keyStatus(ctx context.Context, stdout io.Writer, exitCode *int, load configLoader) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	store, err := newKeySources(cfg).selectStore(ctx, cfg)
	if err != nil {
		*exitCode = agentdomain.ExitUsage
		return err
	}
	if !providerWirings[cfg.Provider].needsKey() {
		_, err = fmt.Fprintf(stdout, "%s needs no API key.\n", providerLabel(cfg.Provider))
		return err
	}
	if onPlan(cfg) {
		return planStatus(stdout, cfg)
	}
	_, err = fmt.Fprintf(stdout, "The API key comes from %s.\n", store.Describe())
	return err
}

func planReminder(cfg configs.Config) string {
	if !onPlan(cfg) {
		return ""
	}
	return stillOnPlan + ".\n"
}

func removeKey(ctx context.Context, stdout io.Writer, exitCode *int, load configLoader) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	sources := newKeySources(cfg)
	writer, err := sources.writer()
	if err != nil {
		return usageError{err.Error()}
	}
	err = writer.Remove(ctx)
	msg := fmt.Sprintf("Removed %s.\n", writer.Describe())
	switch {
	case errors.Is(err, keydomain.ErrKeyMissing):
		msg = fmt.Sprintf("Nothing to remove: %v.\n", err)
	case err != nil:
		*exitCode = agentdomain.ExitError
		return err
	}
	if _, err := io.WriteString(stdout, msg+planReminder(cfg)); err != nil {
		return err
	}
	return removeKeyLeftovers(stdout, exitCode, sources)
}

func removeKeyLeftovers(stdout io.Writer, exitCode *int, sources keySources) error {
	n, err := sources.file.RemoveLeftovers()
	if n > 0 {
		copies := "copy"
		if n > 1 {
			copies = "copies"
		}
		if _, werr := fmt.Fprintf(stdout, "Removed %d leftover %s of the key that an interrupted zest key set left in %s.\n", n, copies, sources.file.Folder()); werr != nil && err == nil {
			err = werr
		}
	}
	if err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	return nil
}

func keyTable() string {
	rows := [][3]string{{"provider", "key file", "variable"}}
	for _, name := range slices.Sorted(maps.Keys(providerWirings)) {
		wiring := providerWirings[name]
		if !wiring.needsKey() {
			rows = append(rows, [3]string{name, "none", "none"})
			continue
		}
		rows = append(rows, [3]string{name, wiring.keyFile, wiring.keyEnv})
	}
	var names, files int
	for _, row := range rows {
		names, files = max(names, len(row[0])), max(files, len(row[1]))
	}
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		lines = append(lines, fmt.Sprintf("  %-*s  %-*s  %s", names, row[0], files, row[1], row[2]))
	}
	return strings.Join(lines, "\n")
}
