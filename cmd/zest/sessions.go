package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/bezmoradi/zest/configs"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

func newSessionsCommand(stdout, stderr io.Writer, exitCode *int, load configLoader) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sessions",
		Short: "List or delete saved sessions",
		Args:  subcommandArgs("zest sessions takes list or rm <id>"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List saved sessions, the most recent first",
		Args:  exactArgs(0, "zest sessions list takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return listSessions(cmd.Context(), stdout, stderr, exitCode, load)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "rm <id>",
		Short: "Delete a saved session",
		Args:  exactArgs(1, "zest sessions rm takes the ID of one session"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return removeSession(cmd.Context(), args[0], stdout, stderr, exitCode, load)
		},
	})
	return cmd
}

func listSessions(ctx context.Context, stdout, stderr io.Writer, exitCode *int, load configLoader) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	sanitizer := newSanitizer()
	store, err := newJournalStore(cfg, sanitizer, stderr, takesNone)
	if err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	summaries, err := store.List()
	if err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	if len(summaries) == 0 {
		_, err := fmt.Fprintln(stdout, "No saved sessions.")
		return err
	}
	sizes := sessionSizes(store, cfg.Paths, summaries)
	columns, _ := windowColumns(stdout)
	table := sessionTable{prompts: []string{"FIRST PROMPT"}, columns: columns, width: sanitizer.Width}
	w := tabwriter.NewWriter(&table.facts, 0, 0, sessionColumnGap, ' ', 0)
	if _, err := fmt.Fprintln(w, "ID\tLAST ACTIVITY\tMODEL\tSIZE\tROOT\t"); err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	keys, home := hiddenKeys(ctx, cfg)(), homeFolder()
	hide := func(text string) string { return agentdomain.HideKeys(text, keys) }
	clean := func(text string) string {
		return sanitizer.Sanitize(agentdomain.HideAsShown(text, hide, sanitizer.Sanitize))
	}
	for i, s := range summaries {
		when := "-"
		if !s.LastActivity.IsZero() {
			when = s.LastActivity.UTC().Format(session.ListTime)
		}
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t\n", sanitizer.Reveal(s.ID), when, sanitizer.Reveal(modelDisplayName(s.Model)), sizes[i].shown(), sanitizer.Reveal(permission.Tilde(s.Root, home))); err != nil {
			*exitCode = agentdomain.ExitError
			return err
		}
		about := s.OpeningWords(clean)
		if note := s.Note(); note != "" {
			about = strings.TrimSpace("(" + sanitizer.Sanitize(note) + ") " + about)
		}
		table.prompts = append(table.prompts, about)
	}
	if err := w.Flush(); err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	if _, err := io.WriteString(stdout, table.text()); err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	for i, size := range sizes {
		if size.err == nil {
			continue
		}
		if err := printNotice(stderr, "warning: couldn't measure the size of session "+sanitizer.Reveal(summaries[i].ID)+": "+sanitizer.Sanitize(size.err.Error())); err != nil {
			*exitCode = agentdomain.ExitError
			return err
		}
	}
	return nil
}

const (
	sessionColumnGap   = 2
	promptColumnAtFull = 20
)

type sessionTable struct {
	facts   bytes.Buffer
	prompts []string
	columns int
	width   func(string) int
}

func (t *sessionTable) text() string {
	rows := strings.Split(strings.TrimSuffix(t.facts.String(), "\n"), "\n")
	factsWidth := 0
	for _, row := range rows {
		factsWidth = max(factsWidth, t.width(row))
	}
	lead, room := "", t.columns-factsWidth
	if tooNarrow := t.columns > 0 && room < promptColumnAtFull; tooNarrow {
		lead = "\n" + strings.Repeat(" ", sessionColumnGap)
		room = t.columns - sessionColumnGap
	}
	var b strings.Builder
	for i, row := range rows {
		prompt := t.prompts[i]
		if t.columns > 0 {
			prompt = cutToWidth(prompt, room, t.width)
		}
		switch {
		case prompt == "":
			row = strings.TrimRight(row, " ")
		case lead != "":
			row = strings.TrimRight(row, " ") + lead + prompt
		default:
			row += prompt
		}
		b.WriteString(row + "\n")
	}
	return b.String()
}

func cutToWidth(text string, columns int, width func(string) int) string {
	if width(text) <= columns {
		return text
	}
	runes := []rune(text)
	kept := sort.Search(len(runes), func(n int) bool { return width(string(runes[:n+1]))+1 > columns })
	return string(runes[:kept]) + "…"
}

func homeFolder() string {
	home, err := os.UserHomeDir()
	if noShortForm := err != nil; noShortForm {
		return ""
	}
	return home
}

func removeSession(ctx context.Context, id string, stdout, stderr io.Writer, exitCode *int, load configLoader) error {
	if !session.ValidSessionID(id) {
		return usageError{fmt.Sprintf("%s is not a valid session ID", quoted(newSanitizer(), id))}
	}
	cfg, err := load()
	if err != nil {
		return err
	}
	sanitizer := newSanitizer()
	var left []error
	store, err := newJournalStore(cfg, sanitizer, stderr, func(_ string, err error) { left = append(left, err) })
	if err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	logger, closeLog, err := newLogger(ctx, cfg, stderr)
	if err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	err = deleteSession(store, logger, cfg, id, stdout)
	for _, l := range left {
		err = errors.Join(err, printNotice(stderr, "warning: "+sanitizer.Sanitize(l.Error())))
	}
	if cerr := closeLog(); cerr != nil {
		err = errors.Join(err, cerr)
	}
	switch {
	case errors.Is(err, session.ErrNotFound):
		*exitCode = agentdomain.ExitUsage
	case err != nil:
		*exitCode = agentdomain.ExitError
	}
	return err
}

func deleteSession(store sessionports.JournalStore, logger contracts.Logger, cfg configs.Config, id string, stdout io.Writer) error {
	ctx := context.Background()
	what := "Deleted session %s.\n"
	err := store.Remove(id)
	if errors.Is(err, session.ErrNotFound) {
		removed, oerr := store.RemoveOrphan(id)
		switch {
		case oerr != nil:
			err = fmt.Errorf("%s\n%w", err.Error(), oerr)
		case removed:
			err, what = nil, "Deleted the files of session %s, which had no journal.\n"
		}
	}
	if err != nil {
		if errors.Is(err, session.ErrLocked) {
			return fmt.Errorf("%w; it wasn't deleted", err)
		}
		return err
	}
	logger.Info(ctx, "session deleted by zest sessions rm", "session", id)
	if err := removeTrace(cfg.Paths, id); err != nil {
		return fmt.Errorf("deleted session %s, but %w", id, err)
	}
	_, err = fmt.Fprintf(stdout, what, id)
	return err
}

func quoted(sanitizer contracts.Sanitizer, text string) string {
	return `"` + sanitizer.RevealLine(text) + `"`
}
