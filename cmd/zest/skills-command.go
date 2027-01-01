package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	listColumnGap = 2
	noteSeparator = " · "
)

func newSkillsCommand(stdout, stderr io.Writer, exitCode *int, load configLoader) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skills",
		Short: "List the skills Zest finds and what is wrong with them",
		Args:  subcommandArgs("`zest skills` takes list"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List your skills, this project's and what is wrong with them",
		Long: "`zest skills list` lists the skills in ~/.agents/skills and in the project's\n" +
			".agents/skills, as `/skills` does in a session, and says on stderr what is\n" +
			"wrong with one.",
		Args: exactArgs(0, "`zest skills list` takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return listSkills(cmd.Context(), stdout, stderr, exitCode, load)
		},
	})
	return cmd
}

func listSkills(ctx context.Context, stdout, stderr io.Writer, exitCode *int, load configLoader) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	root, err := sessionRoot()
	if err == nil {
		err = writeSkills(stdout, stderr, skillList(findSkills(ctx, root, cfg, false), commandsInConfig(cfg)))
	}
	if err != nil {
		*exitCode = agentdomain.ExitError
	}
	return err
}

func writeSkills(stdout, stderr io.Writer, skills agentdomain.Skills) error {
	sanitizer, home := newSanitizer(), homeFolder()
	for _, notice := range skillNotices(skills) {
		if err := printNotice(stderr, sanitizer.Sanitize(notice)); err != nil {
			return err
		}
	}
	w := tabwriter.NewWriter(stdout, 0, 0, listColumnGap, ' ', 0)
	if _, err := fmt.Fprintln(w, "NAME\tWHOSE\tDESCRIPTION"); err != nil {
		return err
	}
	for _, e := range skills.Entries {
		about := strings.Join(append([]string{e.Description}, skills.Notes(e)...), noteSeparator)
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\n", skills.ListedName(sanitizer.RevealLine(e.Name)), e.Whose(), sanitizer.RevealLine(about)); err != nil {
			return err
		}
	}
	if err := w.Flush(); err != nil || !skills.NoneInstalled() {
		return err
	}
	skills.UserFolder = permission.Tilde(skills.UserFolder, home)
	skills.ProjectFolder = permission.Tilde(skills.ProjectFolder, home)
	_, err := fmt.Fprintf(stdout, "\nNo other skills found: %s.\n", sanitizer.Reveal(skills.WhereToPut()))
	return err
}
