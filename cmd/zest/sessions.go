package main

import (
	"errors"
	"fmt"
	"io"
	"text/tabwriter"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
	"github.com/spf13/cobra"
)

func newSessionsCommand(stdout, stderr io.Writer, exitCode *int, load configLoader) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sessions",
		Short: "List or delete saved sessions",
		Args:  exactArgs(0, "zest sessions takes list or rm <id>"),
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
		RunE: func(_ *cobra.Command, args []string) error {
			return removeSession(args[0], stdout, stderr, exitCode, load)
		},
	})
	return cmd
}

func sessionsStore(stderr io.Writer, exitCode *int, load configLoader) (sessionports.JournalStore, error) {
	cfg, err := load()
	if err != nil {
		return nil, err
	}
	store, err := newJournalStore(cfg.Paths, newSanitizer(), stderr)
	if err != nil {
		*exitCode = agentdomain.ExitError
		return nil, err
	}
	return store, nil
}

func listSessions(stdout, stderr io.Writer, exitCode *int, load configLoader) error {
	store, err := sessionsStore(stderr, exitCode, load)
	if err != nil {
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
	sanitizer := newSanitizer()
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(w, "ID\tLAST ACTIVITY\tMODEL\tROOT"); err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	for _, s := range summaries {
		when := "-"
		if !s.LastActivity.IsZero() {
			when = s.LastActivity.Local().Format("2006-01-02 15:04")
		}
		line := fmt.Sprintf("%s\t%s\t%s\t%s", sanitizer.Reveal(s.ID), when, sanitizer.Reveal(s.Model), sanitizer.Reveal(s.Root))
		if s.Unreadable != "" {
			line += "\t(" + sanitizer.Sanitize(s.Unreadable) + ")"
		} else if s.ForkedFrom != "" {
			line += "\t(fork of " + sanitizer.Reveal(s.ForkedFrom) + ")"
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
	return nil
}

func removeSession(id string, stdout, stderr io.Writer, exitCode *int, load configLoader) error {
	if !session.ValidSessionID(id) {
		return usageError{fmt.Sprintf("%q is not a valid session ID", newSanitizer().Reveal(id))}
	}
	cfg, err := load()
	if err != nil {
		return err
	}
	store, err := newJournalStore(cfg.Paths, newSanitizer(), stderr)
	if err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	if err := store.Remove(id); err != nil {
		*exitCode = agentdomain.ExitError
		if errors.Is(err, session.ErrLocked) {
			return fmt.Errorf("%w; it wasn't deleted", err)
		}
		return err
	}
	if err := removeTrace(cfg.Paths, id); err != nil {
		*exitCode = agentdomain.ExitError
		return fmt.Errorf("deleted session %s, but %w", id, err)
	}
	_, err = fmt.Fprintf(stdout, "Deleted session %s.\n", id)
	return err
}
