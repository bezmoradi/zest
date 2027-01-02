package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	themeUsage     = "`zest theme` takes add, list, use or remove"
	previewColumns = 80
	themeLong      = `A theme sets the colors, the marks, the look of the answers, lists and reports
and what stands where around the input. It is one JSON file without any code: it
can't run anything, and Zest's warnings and questions and what says how freely it
may act look the same with every theme.
Exit codes: 0 done, 2 refused with nothing written, 1 when a file couldn't be
written.`
	themeAddLong = "`zest theme add` checks a theme file, shows a preview, says what the theme hides\n" +
		"and which items it names that neither Zest nor your config file has, and copies\n" +
		"it into Zest's themes folder, under the name in the file. It leaves the theme\n" +
		"you use as it is. A theme that is already there is replaced only with\n" +
		"`--replace`."
	themeListLong   = "`zest theme list` shows the built-in themes and yours, which one is in use, what\neach hides, and what is wrong with one that can't be used."
	themeUseLong    = "`zest theme use` saves the theme as ui.theme in the config file, as\n`zest config set ui.theme <name>` does. An open session takes it with `/reload`."
	themeRemoveLong = "`zest theme remove` deletes your theme's file. It refuses the theme in use and the\nbuilt-in ones."
)

type themeCommands struct {
	stdout   io.Writer
	stderr   io.Writer
	exitCode *int
	load     configLoader
	sources  func() configs.Sources
}

func newThemeCommand(stdout, stderr io.Writer, exitCode *int, load configLoader, sources func() configs.Sources) *cobra.Command {
	t := themeCommands{stdout, stderr, exitCode, load, sources}
	cmd := &cobra.Command{
		Use:   "theme",
		Short: "Add, list, choose or remove themes",
		Long:  themeLong,
		Args:  subcommandArgs(themeUsage),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	var replace bool
	add := &cobra.Command{
		Use:     "add <file> [flags]",
		Short:   "Check a theme file, show a preview and add it to your themes",
		Long:    themeAddLong,
		Example: "  zest theme add ./ocean.json",
		Args:    exactArgs(1, "`zest theme add` takes the path of one theme file"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return t.add(cmd.Context(), args[0], replace)
		},
	}
	add.Flags().BoolVar(&replace, "replace", false, "replace the theme of the same name")
	cmd.AddCommand(add,
		&cobra.Command{
			Use:   "list",
			Short: "List the built-in themes and yours",
			Long:  themeListLong,
			Args:  exactArgs(0, "`zest theme list` takes no arguments"),
			RunE: func(*cobra.Command, []string) error {
				return t.list()
			},
		},
		&cobra.Command{
			Use:   "use <name>",
			Short: "Choose the theme for new sessions",
			Long:  themeUseLong,
			Args:  exactArgs(1, "`zest theme use` takes the name of one theme"),
			RunE: func(cmd *cobra.Command, args []string) error {
				return setConfig(cmd.Context(), stdout, stderr, exitCode, sources(), themeKey, args[0])
			},
		},
		&cobra.Command{
			Use:   "remove <name>",
			Short: "Delete one of your themes",
			Long:  themeRemoveLong,
			Args:  exactArgs(1, "`zest theme remove` takes the name of one theme"),
			RunE: func(_ *cobra.Command, args []string) error {
				return t.remove(args[0])
			},
		})
	return cmd
}

func (t themeCommands) refuse(format string, args ...any) error {
	*t.exitCode = agentdomain.ExitUsage
	return usageError{fmt.Sprintf(format, args...)}
}

func (t themeCommands) failed(doing string, err error) error {
	*t.exitCode = agentdomain.ExitError
	return fmt.Errorf("%s: %w", doing, err)
}

func (t themeCommands) add(ctx context.Context, path string, replace bool) error {
	cfg, err := loaded(t.exitCode, t.load)
	if err != nil {
		return err
	}
	symbols, err := symbolWidthSetting(os.Getenv)
	if err != nil {
		*t.exitCode = agentdomain.ExitUsage
		return err
	}
	theme, data, err := tui.ReadSharedTheme(path, standardLook())
	if err != nil {
		*t.exitCode = agentdomain.ExitUsage
		return fmt.Errorf("%w; %s", err, nothingWritten)
	}
	name := theme.Name()
	switch {
	case tui.IsBuiltInTheme(name):
		return t.refuse("%q is the name of a built-in theme: change \"name\" in the file; %s", name, nothingWritten)
	case !configs.ValidThemeName(name):
		return t.refuse("%q isn't a theme name: a name is %s; %s", name, configs.ThemeNameShape, nothingWritten)
	}
	columns := previewColumns
	if window, ok := windowColumns(t.stdout); ok {
		columns = min(columns, window)
	}
	if err := theme.Preview(t.stdout, columns, symbols == tui.SymbolWidthTwo, standardLook(), newSanitizer()); err != nil {
		return t.failed("the preview", err)
	}
	err = configs.AddTheme(ctx, cfg.Paths, name, data, replace)
	if errors.Is(err, configs.ErrThemeThere) {
		return t.refuse("you already have a theme %s; `zest theme add --replace` replaces it; %s", name, nothingWritten)
	}
	if err != nil {
		return t.failed("adding the theme "+name, err)
	}
	next := fmt.Sprintf("`zest theme use %s` chooses it.", name)
	if cfg.Theme == name {
		next = "It is the theme in use: `/reload` shows it in an open session."
	}
	_, err = fmt.Fprintf(t.stdout, "\nTheme %s %s.\n%sAdded to %s. %s\n", name, whatItHides(theme.Hidden()), itemsNobodyHas(theme, cfg.User), newSanitizer().Reveal(permission.Tilde(cfg.Paths.Themes(), homeFolder())), next)
	return err
}

func itemsNobodyHas(theme tui.Theme, user configs.User) string {
	var scripts, panels []string
	for _, item := range user.Items {
		scripts = append(scripts, item.Name)
	}
	for _, e := range user.Extensions {
		if e.Use.Panel {
			panels = append(panels, screen.PanelItemName(e.Name, ""))
		}
	}
	missing := theme.Missing(standardLook().Items, scripts, panels)
	if len(missing) == 0 {
		return ""
	}
	return "It names " + conversation.JoinAnd(missing) + ", and neither Zest nor your config file has an item called that.\n"
}

func whatItHides(items []string) string {
	if len(items) == 0 {
		return "hides nothing"
	}
	return "hides " + conversation.JoinAnd(items)
}

func (t themeCommands) list() error {
	cfg, err := loaded(t.exitCode, t.load)
	if err != nil {
		return err
	}
	themes, err := newThemeFiles(cfg.Paths).List()
	if err != nil {
		*t.exitCode = agentdomain.ExitError
		return err
	}
	sanitizer := newSanitizer()
	w := tabwriter.NewWriter(t.stdout, 0, 0, listColumnGap, ' ', 0)
	if _, err := fmt.Fprintln(w, "NAME\tWHOSE\tABOUT"); err != nil {
		return err
	}
	for _, theme := range themes {
		whose, about := "yours", []string{theme.Appearance}
		switch {
		case theme.BuiltIn:
			whose, about = "built in", []string{"dark and light"}
		case theme.Problem != "":
			about = []string{"can't be used: " + theme.Problem}
		case len(theme.Hides) > 0:
			about = append(about, whatItHides(theme.Hides))
		}
		if theme.Name == cfg.Theme {
			about = append([]string{"in use"}, about...)
		}
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\n", sanitizer.RevealLine(theme.Name), whose, sanitizer.RevealLine(strings.Join(about, noteSeparator))); err != nil {
			return err
		}
	}
	return w.Flush()
}

func (t themeCommands) remove(name string) error {
	cfg, err := loaded(t.exitCode, t.load)
	if err != nil {
		return err
	}
	switch {
	case tui.IsBuiltInTheme(name):
		return t.refuse("%s is built in, so it can't be removed", name)
	case !configs.ValidThemeName(name):
		return t.refuse("%q isn't a theme name: a name is %s", name, configs.ThemeNameShape)
	case name == cfg.Theme:
		return t.refuse("%s is the theme in use; choose another first, such as `zest theme use default`", name)
	}
	err = configs.RemoveTheme(cfg.Paths, name)
	if errors.Is(err, fs.ErrNotExist) {
		return t.refuse("you have no theme %s; `zest theme list` shows them", name)
	}
	if err != nil {
		return t.failed("removing the theme "+name, err)
	}
	_, err = fmt.Fprintf(t.stdout, "Removed the theme %s.\n", name)
	return err
}

func themesThat(fit func(theme tui.ThemeInfo, inUse bool) bool) offeredWords {
	return fromConfig(func(_ *cobra.Command, cfg configs.Config) []string {
		themes, err := newThemeFiles(cfg.Paths).List()
		if nothingToOffer := err != nil; nothingToOffer {
			return nil
		}
		var names []string
		for _, theme := range slices.DeleteFunc(themes, func(theme tui.ThemeInfo) bool {
			return !configs.ValidThemeName(theme.Name) || !fit(theme, theme.Name == cfg.Theme)
		}) {
			names = append(names, theme.Name)
		}
		return names
	})
}
