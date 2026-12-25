package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/bezmoradi/zest/configs"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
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
		RunE: func(*cobra.Command, []string) error {
			return listSessions(stdout, stderr, exitCode, load)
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

func listSessions(stdout, stderr io.Writer, exitCode *int, load configLoader) error {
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
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(w, "ID\tLAST ACTIVITY\tMODEL\tSIZE\tROOT"); err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	for i, s := range summaries {
		when := "-"
		if !s.LastActivity.IsZero() {
			when = s.LastActivity.UTC().Format(session.ListTime)
		}
		line := fmt.Sprintf("%s\t%s\t%s\t%s\t%s", sanitizer.Reveal(s.ID), when, sanitizer.Reveal(modelDisplayName(s.Model)), sizes[i].shown(), sanitizer.Reveal(s.Root))
		if note := s.Note(); note != "" {
			line += "\t(" + sanitizer.Sanitize(note) + ")"
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			*exitCode = agentdomain.ExitError
			return err
		}
	}
	if err := w.Flush(); err != nil {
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
