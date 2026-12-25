package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/adapters/extensions/wazero"
	"github.com/bezmoradi/zest/internal/adapters/prompters/terminal"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	extensionUsage    = "zest extension takes add, pin, on, off, clear, remove or list"
	maxAnswerBytes    = 64
	copyFileMode      = 0o600
	shortHashDigits   = 12
	nextSessionLine   = "applies from the next session"
	nothingWritten    = "nothing was written"
	doorsNotConfirmed = "doors not confirmed; " + nothingWritten
	buildNotTrusted   = "build not trusted; " + nothingWritten
)

const extensionLong = `Extensions are WebAssembly modules that filter what the model reads from a
tool, check a command or an edit before it runs, or add tools. They come only
from [[extensions]] entries in your config file, never from the project, and
each is pinned by its SHA-256. An extension asks at install for the doors it
needs (files, the network, commands, ...); you confirm all of them or it isn't
installed. Changes apply from the next session. Exit codes: 0 done, 2 refused
or not confirmed with nothing written, 1 when the config file couldn't be
written.`

const (
	extensionAddLong = `zest extension add checks a .wasm module, asks it what it does, shows the
doors it asks for and, once you confirm them, adds an [[extensions]] entry
pinned by the module's SHA-256. Name at least one kind: --filter, which filters
the output of the tools named, --command-check, which checks the commands of
the tools named, --edit-check, which checks every edit, or --tool, which offers
the extension's tools to the model. Without a terminal, --grant confirms the
doors instead, once for each door the module asks for.`
	extensionPinLong = `zest extension pin trusts a new build of an extension: it loads the module as
it is now, or with --copy the file at that path, shows the pinned and the new
hash and every door it asks for, marking new ones, and asks, even when no door
is new, since a new build is new code. Yes writes the new hash and doors.
Without a terminal, --yes confirms the new build instead, and --grant each door
it asks for; one doesn't replace the other.`
	extensionOnLong = `zest extension on loads the module and checks it against its pin and its
doors, then turns the extension on. A changed file or a door not granted is
refused: zest extension pin trusts the new build.`
	extensionOffLong = `zest extension off turns an extension off, so it acts as if it weren't
installed and its module isn't read. Its entry, pin and data stay.`
	extensionClearLong = `zest extension clear empties the extension's state folder and keeps the
extension, its pin and whether it is on. It works on an extension that is off
or whose module changed, since it doesn't load the module.`
	extensionRemoveLong = `zest extension remove deletes the extension's entry and its state folder, and
Zest's copy of its module when the entry uses one; never your own file. It
says what it deleted.`
	extensionListLong = `zest extension list shows each extension in the config file: whether it is on,
what it is used for, its doors, the doors it is granted but doesn't declare,
its module and short hash, whether the file changed since it was pinned, and
the size of its data.`
	grantUsage = "confirm this `door` with no terminal; once per door"
	yesUsage   = "confirm the new build with no terminal"
)

type scriptAnswers struct {
	grants []string
	yes    bool
}

type extensionManager struct {
	ctx       context.Context
	stdin     io.Reader
	stdout    io.Writer
	exitCode  *int
	load      configLoader
	sources   func() configs.Sources
	loader    agentports.ExtensionLoader
	sanitizer contracts.Sanitizer
	words     managerWords
	declared  func(configs.Extension) ([]permission.Door, bool, error)
}

type managerWords struct {
	giveName    string
	otherName   string
	listed      string
	copyNothing string
	pinOwn      string
	copyAgain   string
}

var (
	commandWords = managerWords{
		giveName:    "give one with --name",
		otherName:   "pick another --name",
		listed:      "; zest extension list shows them",
		copyNothing: "--copy has nothing to replace",
		pinOwn:      "run zest extension pin %s without --copy",
		copyAgain:   "--copy",
	}
	menuWords = managerWords{
		giveName:    "type one in Name",
		otherName:   "type another Name",
		copyNothing: "a new file has nothing to replace",
		pinOwn:      "re-pin %s with no file",
		copyAgain:   "Copy into Zest's folder ticked",
	}
)

type addOptions struct {
	name         string
	copy         bool
	filter       []string
	commandCheck []string
	editCheck    bool
	tool         bool
	grants       []string
}

func newExtensionCommand(stdin io.Reader, stdout io.Writer, exitCode *int, load configLoader, sources func() configs.Sources) *cobra.Command {
	m := func(cmd *cobra.Command) *extensionManager {
		manager := &extensionManager{ctx: cmd.Context(), stdin: stdin, stdout: stdout, exitCode: exitCode, load: load, sources: sources, loader: processExtensionLoader(), sanitizer: newSanitizer(), words: commandWords}
		manager.declared = manager.declaredWhenLoaded
		return manager
	}
	cmd := &cobra.Command{
		Use:   "extension",
		Short: "Add, pin, turn on or off, clear, remove or list Wasm extensions",
		Long:  extensionLong,
		Args:  subcommandArgs(extensionUsage),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	var add addOptions
	addCmd := &cobra.Command{
		Use:   "add <path> <kind>... [flags]",
		Short: "Check a module, confirm its doors and add it to the config file",
		Long:  extensionAddLong,
		Args:  exactArgs(1, "zest extension add takes the path of one .wasm module"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return m(cmd).add(args[0], add)
		},
	}
	addCmd.Flags().StringVar(&add.name, "name", "", "the entry's `name` (default: file name minus .wasm)")
	addCmd.Flags().BoolVar(&add.copy, "copy", false, "use a copy of the module in Zest's config folder")
	addCmd.Flags().StringSliceVar(&add.filter, "filter", nil, "filter these `tools`' output, such as bash,read")
	addCmd.Flags().StringSliceVar(&add.commandCheck, "command-check", nil, "check the commands of these `tools`, such as bash")
	addCmd.Flags().BoolVar(&add.editCheck, "edit-check", false, "check every edit")
	addCmd.Flags().BoolVar(&add.tool, "tool", false, "offer the extension's tools to the model")
	addCmd.Flags().StringArrayVar(&add.grants, "grant", nil, grantUsage)
	cmd.AddCommand(addCmd)
	var pinCopy string
	var pinAnswers scriptAnswers
	pinCmd := &cobra.Command{
		Use:   "pin <name> [flags]",
		Short: "Trust a new build: show its hash and doors, confirm, and pin it",
		Long:  extensionPinLong,
		Args:  exactArgs(1, "zest extension pin takes the name of one extension"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return m(cmd).pin(args[0], pinCopy, pinAnswers)
		},
	}
	pinCmd.Flags().StringVar(&pinCopy, "copy", "", "take the new build from this `path` into Zest's copy")
	pinCmd.Flags().StringArrayVar(&pinAnswers.grants, "grant", nil, grantUsage)
	pinCmd.Flags().BoolVar(&pinAnswers.yes, "yes", false, yesUsage)
	cmd.AddCommand(pinCmd)
	for _, on := range []bool{true, false} {
		use, short, long := "on <name>", "Turn an extension back on, after checking it still matches its pin", extensionOnLong
		if !on {
			use, short, long = "off <name>", "Turn an extension off, so it acts as if it weren't installed", extensionOffLong
		}
		cmd.AddCommand(&cobra.Command{
			Use:   use,
			Short: short,
			Long:  long,
			Args:  exactArgs(1, "zest extension "+strings.Fields(use)[0]+" takes the name of one extension"),
			RunE: func(cmd *cobra.Command, args []string) error {
				return m(cmd).turn(args[0], on)
			},
		})
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "clear <name>",
		Short: "Empty an extension's state folder, keeping the extension",
		Long:  extensionClearLong,
		Args:  exactArgs(1, "zest extension clear takes the name of one extension"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return m(cmd).clear(args[0])
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "remove <name>",
		Short: "Remove an extension, its state and Zest's copy of its module",
		Long:  extensionRemoveLong,
		Args:  exactArgs(1, "zest extension remove takes the name of one extension"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return m(cmd).remove(args[0])
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List the extensions in the config file",
		Long:  extensionListLong,
		Args:  exactArgs(0, "zest extension list takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return m(cmd).list()
		},
	})
	return cmd
}

func (m *extensionManager) refuse(format string, args ...any) error {
	*m.exitCode = agentdomain.ExitUsage
	return usageError{fmt.Sprintf(format, args...)}
}

func (m *extensionManager) failed(err error) error {
	if _, ok := errors.AsType[*agentdomain.ExtensionError](err); ok {
		*m.exitCode = agentdomain.ExitUsage
		return usageError{err.Error()}
	}
	*m.exitCode = configWriteExit(err)
	return err
}

func (m *extensionManager) config() (configs.Config, error) {
	cfg, err := m.load()
	if err != nil {
		*m.exitCode = agentdomain.ExitUsage
	}
	return cfg, err
}

func (m *extensionManager) entry(cfg configs.Config, name string) (configs.Extension, error) {
	i := slices.IndexFunc(cfg.User.Extensions, func(e configs.Extension) bool { return e.Name == name })
	if i < 0 {
		return configs.Extension{}, m.refuse("there is no extension named %s in %s%s", m.sanitizer.Reveal(name), m.sanitizer.Reveal(cfg.Paths.UserConfig()), m.words.listed)
	}
	return cfg.User.Extensions[i], nil
}

func (o addOptions) use() (configs.ExtensionUse, error) {
	use := configs.ExtensionUse{FilterTools: o.filter, CheckTools: o.commandCheck, Filter: len(o.filter) > 0, Check: len(o.commandCheck) > 0, EditCheck: o.editCheck, Tool: o.tool}
	if len(use.Kinds()) == 0 {
		return use, usageError{"zest extension add needs what the extension is used for: one or more of --filter <tools>, --command-check <tools>, --edit-check and --tool"}
	}
	return use, nil
}

type addPlan struct {
	entry    configs.Extension
	loaded   agentdomain.LoadedExtension
	source   string
	copied   bool
	copyPath string
}

func (m *extensionManager) add(path string, o addOptions) error {
	plan, err := m.planAdd(path, o)
	if err != nil {
		return err
	}
	if err := m.confirm(plan.entry.Name+" asks for:", plan.loaded.Description.Doors, nil, scriptAnswers{grants: o.grants}, false); err != nil {
		return err
	}
	return m.finishAdd(plan)
}

func (m *extensionManager) planAdd(path string, o addOptions) (addPlan, error) {
	use, err := o.use()
	if err != nil {
		*m.exitCode = agentdomain.ExitUsage
		return addPlan{}, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return addPlan{}, m.refuse("can't make %s absolute: %v", m.sanitizer.Reveal(path), err)
	}
	name := o.name
	if name == "" {
		name = defaultExtensionName(abs)
	}
	if !configs.ValidExtensionName(name) {
		if o.name == "" {
			if _, err := m.loader.Load(m.ctx, m.sanitizer.Reveal(name), abs, ""); err != nil {
				return addPlan{}, m.failed(err)
			}
		}
		return addPlan{}, m.refuse("the extension's name %s must be 1 to %d lowercase letters, digits and hyphens, starting with a letter; %s", quoted(m.sanitizer, name), configs.MaxExtensionNameLength, m.words.giveName)
	}
	cfg, err := m.config()
	if err != nil {
		return addPlan{}, err
	}
	if err := use.CheckNames(cfg.User.Tools); err != nil {
		return addPlan{}, m.refuse("%v; %s", err, nothingWritten)
	}
	if slices.ContainsFunc(cfg.User.Extensions, func(e configs.Extension) bool { return e.Name == name }) {
		return addPlan{}, m.refuse("there is already an extension named %s; %s, or remove it first", name, m.words.otherName)
	}
	copyPath := filepath.Join(cfg.Paths.Config, copiesFolder, name+wasmSuffix)
	if o.copy {
		if _, err := os.Lstat(copyPath); err == nil {
			return addPlan{}, m.refuse("%s already exists; remove it, or %s", m.sanitizer.Reveal(copyPath), m.words.otherName)
		}
	}
	loaded, err := m.loader.Load(m.ctx, name, abs, "")
	if err != nil {
		return addPlan{}, m.failed(err)
	}
	entry := configs.Extension{Name: name, Module: abs, SHA256: loaded.SHA256, Grants: loaded.Description.Doors, Enabled: true, Use: use}
	if err := m.installCheck(cfg, entry, loaded.Description); err != nil {
		return addPlan{}, err
	}
	return addPlan{entry: entry, loaded: loaded, source: abs, copied: o.copy, copyPath: copyPath}, nil
}

func defaultExtensionName(path string) string {
	return strings.TrimSuffix(filepath.Base(path), wasmSuffix)
}

func (m *extensionManager) finishAdd(plan addPlan) error {
	entry := plan.entry
	var copyModule configs.ModuleCopy
	if plan.copied {
		entry.Module = plan.copyPath
		copyModule = func() (func() error, error) { return writeNewCopy(plan.copyPath, plan.loaded.Module) }
	}
	written, err := configs.AddExtension(m.ctx, m.sources(), entry, copyModule)
	if err != nil {
		return m.failed(err)
	}
	return m.report("Added", entry, plan.loaded, written, plan.source, plan.copied)
}

func (m *extensionManager) installCheck(cfg configs.Config, entry configs.Extension, d agentdomain.ExtensionDescription) error {
	check, err := newExtensionCheck(cfg, "", true)
	if err != nil {
		return err
	}
	if v := check.verdict(entry, d); v.refused != nil {
		*m.exitCode = agentdomain.ExitUsage
		return usageError{v.refused.Error()}
	}
	return nil
}

type confirmation struct {
	question string
	yes      string
	declined string
}

func confirmWords(doors []permission.Door, pin bool) confirmation {
	switch {
	case len(doors) > 0:
		return confirmation{question: "Allow all of these?", yes: "yes, allow all of these", declined: doorsNotConfirmed}
	case pin:
		return confirmation{question: "Trust this build?", yes: "yes, trust it", declined: buildNotTrusted}
	}
	return confirmation{question: "Add it?", yes: "yes, add it", declined: "not confirmed; " + nothingWritten}
}

func (m *extensionManager) confirm(heading string, doors, old []permission.Door, answers scriptAnswers, pin bool) error {
	if !isTerminal(m.stdin) {
		return m.matchAnswers(doors, answers, pin)
	}
	if len(answers.grants) > 0 {
		return m.refuse("--grant is for runs without a terminal; here Zest shows the doors and asks")
	}
	if answers.yes {
		return m.refuse("--yes is for runs without a terminal; here Zest shows the new build and asks")
	}
	if !pin && len(doors) == 0 {
		return nil
	}
	words := confirmWords(doors, pin)
	if _, err := io.WriteString(m.stdout, m.doorList(heading, doors, old)+words.question+" [y/N] "); err != nil {
		return err
	}
	answer, err := bufio.NewReader(io.LimitReader(m.stdin, maxAnswerBytes)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
		return m.refuse("%s", words.declined)
	}
	return nil
}

func (m *extensionManager) doorList(heading string, doors, old []permission.Door) string {
	var b strings.Builder
	b.WriteString(heading + "\n")
	if len(doors) == 0 {
		b.WriteString("  no doors\n")
	}
	for _, d := range doors {
		words := m.sanitizer.Reveal(doorWords(d))
		if old != nil && !slices.Contains(old, d) {
			words = "(new) " + words
		}
		b.WriteString(m.wrapped("  ", words, "    ") + "\n")
	}
	return b.String()
}

func (m *extensionManager) wrapped(lead, text, indent string) string {
	out, ok := m.stdout.(*os.File)
	if !ok || !isTerminal(out) {
		return lead + text
	}
	size, err := unix.IoctlGetWinsize(int(out.Fd()), unix.TIOCGWINSZ)
	if err != nil || size.Col == 0 {
		return lead + text
	}
	return terminal.WrapWords(lead, text, indent, int(size.Col), m.sanitizer.Width)
}

func joinDoors(doors []permission.Door) string {
	names := make([]string, len(doors))
	for i, door := range doors {
		names[i] = door.String()
	}
	return strings.Join(names, ", ")
}

func (m *extensionManager) matchAnswers(doors []permission.Door, answers scriptAnswers, pin bool) error {
	unconfirmed := pin && !answers.yes
	given, err := permission.ParseDoors(answers.grants)
	if err != nil {
		return m.refuse("--grant: %v; %s", err, doorsNotConfirmed)
	}
	if missing := permission.UngrantedDoors(doors, given); len(missing) > 0 {
		flags := make([]string, len(missing))
		for i, door := range missing {
			flags[i] = fmt.Sprintf("--grant '%s'", door)
		}
		build := ""
		if unconfirmed {
			build = ", and the new build with --yes"
		}
		if len(missing) == 1 {
			return m.refuse("the module asks for the door %s; without a terminal, confirm it with %s%s; %s", missing[0], flags[0], build, doorsNotConfirmed)
		}
		return m.refuse("the module asks for %d doors no --grant confirms: %s; without a terminal, confirm each: %s%s; %s", len(missing), joinDoors(missing), strings.Join(flags, " "), build, doorsNotConfirmed)
	}
	if extra := permission.UngrantedDoors(given, doors); len(extra) > 0 {
		return m.refuse("%s; %s", extraGrants(extra, unconfirmed), doorsNotConfirmed)
	}
	if unconfirmed {
		return m.refuse("without a terminal, confirm the new build with --yes; %s", buildNotTrusted)
	}
	return nil
}

func extraGrants(extra []permission.Door, unconfirmed bool) string {
	flags := make([]string, len(extra))
	for i, door := range extra {
		flags[i] = fmt.Sprintf("--grant %s", door)
	}
	names, door, them := "names", "a door", "it"
	if len(extra) > 1 {
		names, door, them = "name", "doors", "them"
	}
	text := fmt.Sprintf("%s %s %s the module doesn't ask for", strings.Join(flags, " and "), names, door)
	if unconfirmed {
		text += fmt.Sprintf(": leave %s out, and confirm the new build with --yes", them)
	}
	return text
}

func (m *extensionManager) report(verb string, entry configs.Extension, loaded agentdomain.LoadedExtension, written, source string, copied bool) error {
	d := loaded.Description
	var b strings.Builder
	fmt.Fprintf(&b, "%s extension %s to %s.\n", verb, entry.Name, m.sanitizer.Reveal(written))
	fmt.Fprintf(&b, "  sha256     %s\n", entry.SHA256)
	if copied {
		fmt.Fprintf(&b, "  module     %s (Zest's copy of %s)\n", m.sanitizer.Reveal(entry.Module), m.sanitizer.Reveal(source))
	} else {
		fmt.Fprintf(&b, "  module     %s\n", m.sanitizer.Reveal(entry.Module))
	}
	fmt.Fprintf(&b, "  kinds      %s\n", useText(entry.Use))
	fmt.Fprintf(&b, "  doors      %s\n", m.sanitizer.Reveal(doorsText(entry.Grants)))
	fmt.Fprintf(&b, "  resources  %d MiB, %d s, %s bytes of input\n", d.Resources.MemoryMiB, d.Resources.TimeoutSeconds, permission.GroupDigits(d.Resources.MaxInputBytes))
	if !copied {
		if note := m.copyNote(entry.Module); note != "" {
			b.WriteString(m.wrapped("", note, "") + "\n")
		}
	}
	b.WriteString("This " + nextSessionLine + ".\n")
	_, err := io.WriteString(m.stdout, b.String())
	return err
}

func (m *extensionManager) copyNote(module string) string {
	root, err := sessionRoot()
	if err == nil && contain.Within(root, module) {
		return "Note: the module is inside this folder, where the model's commands can change it; a change is refused at load by its pin, and --copy keeps a copy out of reach."
	}
	for dir := filepath.Dir(module); ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return "Note: the module is inside a git work tree, where a build can replace it; a change is refused at load by its pin, and --copy keeps a copy out of reach."
		}
		if filepath.Dir(dir) == dir {
			return ""
		}
	}
}

func useText(u configs.ExtensionUse) string {
	var parts []string
	if u.Filter {
		parts = append(parts, "output_filter ("+strings.Join(u.FilterTools, ", ")+")")
	}
	if u.Check {
		parts = append(parts, "command_check ("+strings.Join(u.CheckTools, ", ")+")")
	}
	if u.EditCheck {
		parts = append(parts, "edit_check")
	}
	if u.Tool {
		parts = append(parts, "tool")
	}
	return strings.Join(parts, ", ")
}

func doorsText(doors []permission.Door) string {
	if len(doors) == 0 {
		return "none"
	}
	texts := make([]string, len(doors))
	for i, d := range doors {
		texts[i] = d.String()
	}
	return strings.Join(texts, ", ")
}

const nameRisk = " (and to whatever address that name leads to, including this computer and your local network)"

func doorWords(d permission.Door) string {
	switch d.Kind {
	case permission.DoorFilesRead, permission.DoorFilesWrite:
		verb := "read files"
		if d.Kind == permission.DoorFilesWrite {
			verb = "read and change files"
		}
		if d.Target == permission.ProjectFolder {
			return verb + " in the project"
		}
		return verb + " in " + d.Target
	case permission.DoorHTTP:
		if d.Target == permission.AnyTarget {
			return "send HTTP requests to any server, including this computer and your local network"
		}
		return "send HTTP requests to " + d.Target + hostRisk(d.Target)
	case permission.DoorNetConnect:
		if d.Target == permission.AnyTarget {
			return "open network connections (TCP, UDP, TLS) to any server, including this computer and your local network"
		}
		return "open network connections (TCP, UDP, TLS) to " + d.Target + hostRisk(d.Target)
	case permission.DoorNetListen:
		if d.Target == permission.AnyTarget {
			return "listen for network connections from other computers (every address)"
		}
		if addr, err := netip.ParseAddr(strings.Trim(d.Target, "[]")); err == nil && addr.IsLoopback() {
			return "listen for network connections on this computer only (" + d.Target + ")"
		}
		return "listen for network connections on " + d.Target + ", which other computers can reach"
	case permission.DoorExec:
		return "run commands as you, which can read anything you can, Zest's key file included; those that would ask under autopilot, such as git push, still ask"
	case permission.DoorEnv:
		return "read the environment variable " + d.Target
	case permission.DoorState:
		return "keep its files across sessions and projects"
	case permission.DoorModel:
		return "send its own requests to the AI through Zest"
	case permission.DoorUser:
		return "show you messages and ask you questions"
	case permission.DoorClock:
		return "read the real clock and wait"
	case permission.DoorRandom:
		return "use real random numbers"
	}
	return d.String()
}

func hostRisk(target string) string {
	if strings.HasPrefix(target, "[") {
		return ""
	}
	if _, err := netip.ParseAddr(target); err == nil {
		return ""
	}
	return nameRisk
}

func zestCopy(cfg configs.Config, module string) bool {
	return filepath.Dir(module) == filepath.Join(cfg.Paths.Config, copiesFolder)
}

func writeNewCopy(path string, data []byte) (func() error, error) {
	if err := configs.EnsureDir(filepath.Dir(path)); err != nil {
		return nil, fmt.Errorf("creating %s: %w", filepath.Dir(path), err)
	}
	if err := writeCopy(path, data, true); err != nil {
		return nil, err
	}
	return func() error { return os.Remove(path) }, nil
}

func replaceCopy(path string, data []byte) (func() error, error) {
	old, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading Zest's copy %s: %w", path, err)
	}
	if err := writeCopy(path, data, false); err != nil {
		return nil, err
	}
	return func() error { return writeCopy(path, old, false) }, nil
}

func writeCopy(path string, data []byte, fresh bool) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("writing Zest's copy: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, ignoreMissing(os.Remove(tmp.Name())))
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return errors.Join(fmt.Errorf("writing %s: %w", tmp.Name(), err), tmp.Close())
	}
	if err := tmp.Chmod(copyFileMode); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Sync(); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if fresh {
		if err := os.Link(tmp.Name(), path); err != nil {
			return fmt.Errorf("writing Zest's copy %s: %w", path, err)
		}
		return os.Remove(tmp.Name())
	}
	return os.Rename(tmp.Name(), path)
}

func ignoreMissing(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

type pinPlan struct {
	entry    configs.Extension
	updated  configs.Extension
	loaded   agentdomain.LoadedExtension
	source   string
	copyFrom string
	heading  string
}

func (m *extensionManager) pin(name, copyFrom string, answers scriptAnswers) error {
	plan, pinned, err := m.planPin(name, copyFrom)
	if err != nil || pinned {
		return err
	}
	if err := m.confirm(plan.heading, plan.loaded.Description.Doors, plan.entry.Grants, answers, plan.loaded.SHA256 != plan.entry.SHA256); err != nil {
		return err
	}
	return m.finishPin(plan)
}

func (m *extensionManager) planPin(name, copyFrom string) (pinPlan, bool, error) {
	cfg, err := m.config()
	if err != nil {
		return pinPlan{}, false, err
	}
	entry, err := m.entry(cfg, name)
	if err != nil {
		return pinPlan{}, false, err
	}
	source := entry.Module
	if copyFrom != "" {
		if !zestCopy(cfg, entry.Module) {
			return pinPlan{}, false, m.refuse("%s uses your own file %s, not Zest's copy, so %s: %s after rebuilding it there, or edit module in %s, or remove it and add it again with %s", name, m.sanitizer.Reveal(entry.Module), m.words.copyNothing, fmt.Sprintf(m.words.pinOwn, name), m.sanitizer.Reveal(cfg.Paths.UserConfig()), m.words.copyAgain)
		}
		if source, err = filepath.Abs(copyFrom); err != nil {
			return pinPlan{}, false, m.refuse("can't make %s absolute: %v", m.sanitizer.Reveal(copyFrom), err)
		}
	}
	loaded, err := m.loader.Load(m.ctx, name, source, "")
	if err != nil {
		return pinPlan{}, false, m.failed(err)
	}
	sameBuild := loaded.SHA256 == entry.SHA256
	if sameBuild && len(permission.UngrantedDoors(loaded.Description.Doors, entry.Grants)) == 0 {
		_, err := fmt.Fprintf(m.stdout, "%s is already pinned to %s; nothing was written.\n", name, entry.SHA256)
		return pinPlan{}, true, err
	}
	updated := entry
	updated.SHA256, updated.Grants = loaded.SHA256, loaded.Description.Doors
	if err := m.installCheck(cfg, updated, loaded.Description); err != nil {
		return pinPlan{}, false, err
	}
	if sameBuild {
		return pinPlan{entry: entry, updated: updated, loaded: loaded, source: source, copyFrom: copyFrom, heading: name + " asks for:"}, false, nil
	}
	heading := fmt.Sprintf("%s has a new build:\n  pinned     %s\n  now        %s\n  module     %s, modified %s\n%s asks for:", name, entry.SHA256, loaded.SHA256, m.sanitizer.Reveal(source), loaded.ModTime.Local().Format(modTimeShown), name)
	return pinPlan{entry: entry, updated: updated, loaded: loaded, source: source, copyFrom: copyFrom, heading: heading}, false, nil
}

func (m *extensionManager) finishPin(plan pinPlan) error {
	var copyModule configs.ModuleCopy
	if plan.copyFrom != "" {
		copyModule = func() (func() error, error) { return replaceCopy(plan.entry.Module, plan.loaded.Module) }
	}
	written, err := configs.UpdateExtension(m.ctx, m.sources(), plan.updated, copyModule)
	if err != nil {
		return m.failed(err)
	}
	return m.report("Pinned", plan.updated, plan.loaded, written, plan.source, plan.copyFrom != "")
}

const modTimeShown = "2006-01-02 15:04"

func (m *extensionManager) turn(name string, on bool) error {
	cfg, err := m.config()
	if err != nil {
		return err
	}
	entry, err := m.entry(cfg, name)
	if err != nil {
		return err
	}
	if on {
		loaded, err := m.loader.Load(m.ctx, name, entry.Module, entry.SHA256)
		if err != nil {
			return m.failed(err)
		}
		check, err := newExtensionCheck(cfg, "", false)
		if err != nil {
			return err
		}
		if v := check.verdict(entry, loaded.Description); v.refused != nil {
			return m.failed(v.refused)
		}
	}
	if entry.Enabled == on {
		_, err := fmt.Fprintf(m.stdout, "%s is already %s; nothing was written.\n", name, onOff(on))
		return err
	}
	entry.Enabled = on
	written, err := configs.UpdateExtension(m.ctx, m.sources(), entry, nil)
	if err != nil {
		return m.failed(err)
	}
	_, err = fmt.Fprintf(m.stdout, "Turned %s %s in %s; this %s.\n", name, onOff(on), m.sanitizer.Reveal(written), nextSessionLine)
	return err
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func (m *extensionManager) stateFailed(name string, err error) error {
	*m.exitCode = agentdomain.ExitError
	if errors.Is(err, wazero.ErrStateBusy) {
		return fmt.Errorf("%s is running; try again", name)
	}
	return err
}

func (m *extensionManager) clear(name string) error {
	cfg, err := m.config()
	if err != nil {
		return err
	}
	if _, err := m.entry(cfg, name); err != nil {
		return err
	}
	deleted, found, err := wazero.ClearState(m.ctx, cfg.Paths.ExtensionState(name))
	if err != nil {
		return m.stateFailed(name, err)
	}
	if !found {
		_, err = fmt.Fprintf(m.stdout, "%s has no data; nothing was deleted.\n", name)
		return err
	}
	_, err = fmt.Fprintf(m.stdout, "Cleared %s: %s deleted.\n", name, agentdomain.StateSize(deleted))
	return err
}

func (m *extensionManager) remove(name string) error {
	cfg, err := m.config()
	if err != nil {
		return err
	}
	entry, err := m.entry(cfg, name)
	if err != nil {
		return err
	}
	folder := cfg.Paths.ExtensionState(name)
	held, err := wazero.HoldState(m.ctx, folder)
	if err != nil {
		return m.stateFailed(name, err)
	}
	written, err := configs.RemoveExtension(m.ctx, m.sources(), name)
	if err != nil {
		return errors.Join(m.failed(err), held.Release())
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Removed extension %s from %s.\n", name, m.sanitizer.Reveal(written))
	deleted, found, err := held.Remove()
	if err != nil {
		*m.exitCode = agentdomain.ExitError
		return fmt.Errorf("the entry was removed, but its state folder %s wasn't: %w", m.sanitizer.Reveal(folder), err)
	}
	if found {
		fmt.Fprintf(&b, "Deleted its state folder %s (%s).\n", m.sanitizer.Reveal(folder), agentdomain.StateSize(deleted))
	}
	module := m.sanitizer.Reveal(entry.Module)
	switch {
	case zestCopy(cfg, entry.Module):
		err := os.Remove(entry.Module)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			fmt.Fprintf(&b, "Zest's copy %s was already gone.\n", module)
		case err != nil:
			*m.exitCode = agentdomain.ExitError
			return fmt.Errorf("the entry was removed, but Zest's copy %s wasn't: %w", module, err)
		default:
			fmt.Fprintf(&b, "Deleted Zest's copy %s.\n", module)
		}
	default:
		if _, err := os.Lstat(entry.Module); errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(&b, "Your module %s was already gone.\n", module)
		} else {
			fmt.Fprintf(&b, "Kept your module %s.\n", module)
		}
	}
	_, err = io.WriteString(m.stdout, b.String())
	return err
}

type listedExtension struct {
	name   string
	on     bool
	kinds  string
	doors  string
	unused string
	module string
	copied bool
	hash   string
	file   string
}

func (m *extensionManager) listed() ([]listedExtension, configs.Config, error) {
	cfg, err := m.config()
	if err != nil {
		return nil, configs.Config{}, err
	}
	listed := make([]listedExtension, 0, len(cfg.User.Extensions))
	for _, e := range cfg.User.Extensions {
		file := fileState(e)
		doors, unused := e.Grants, []permission.Door(nil)
		if e.Enabled && file == "" {
			declared, known, err := m.declared(e)
			if err != nil {
				failed, ok := errors.AsType[*agentdomain.ExtensionError](err)
				if !ok {
					return nil, configs.Config{}, err
				}
				file = ", " + m.sanitizer.Reveal(failed.Problem)
			}
			if known {
				unused = permission.UngrantedDoors(e.Grants, declared)
				doors = permission.UngrantedDoors(e.Grants, unused)
			}
		}
		listed = append(listed, listedExtension{
			name:   e.Name,
			on:     e.Enabled,
			kinds:  useText(e.Use),
			doors:  m.sanitizer.Reveal(doorsText(doors)),
			unused: m.sanitizer.Reveal(unusedText(unused)),
			module: m.sanitizer.Reveal(e.Module),
			copied: zestCopy(cfg, e.Module),
			hash:   e.SHA256[:shortHashDigits],
			file:   file,
		})
	}
	return listed, cfg, nil
}

func unusedText(doors []permission.Door) string {
	if len(doors) == 0 {
		return ""
	}
	return doorsText(doors) + " (granted, but not declared by the module)"
}

func (m *extensionManager) declaredWhenLoaded(e configs.Extension) ([]permission.Door, bool, error) {
	loaded, err := m.loader.Load(m.ctx, e.Name, e.Module, e.SHA256)
	if err != nil {
		return nil, false, err
	}
	return loaded.Description.Doors, true, nil
}

func (m *extensionManager) list() error {
	listed, cfg, err := m.listed()
	if err != nil {
		return err
	}
	if len(listed) == 0 {
		_, err := fmt.Fprintf(m.stdout, "no extensions in %s; zest extension add adds one\n", m.sanitizer.Reveal(cfg.Paths.UserConfig()))
		return err
	}
	var b strings.Builder
	for i, e := range listed {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%s  %s\n", e.name, onOff(e.on))
		fmt.Fprintf(&b, "  kinds   %s\n", e.kinds)
		fmt.Fprintf(&b, "  doors   %s\n", e.doors)
		if e.unused != "" {
			fmt.Fprintf(&b, "  unused  %s\n", e.unused)
		}
		module := e.module
		if e.copied {
			module += " (Zest's copy)"
		}
		fmt.Fprintf(&b, "  module  %s\n", module)
		fmt.Fprintf(&b, "  sha256  %s%s\n", e.hash, e.file)
		data, _, err := m.dataSize(cfg, e.name)
		if err != nil {
			*m.exitCode = agentdomain.ExitError
			return err
		}
		fmt.Fprintf(&b, "  data    %s\n", data)
	}
	_, err = io.WriteString(m.stdout, b.String())
	return err
}

func (m *extensionManager) dataSize(cfg configs.Config, name string) (string, int64, error) {
	size, found, err := wazero.StateUsage(m.ctx, cfg.Paths.ExtensionState(name))
	if err != nil {
		return "", 0, fmt.Errorf("counting the data of %s: %w", name, err)
	}
	if !found {
		return "-", 0, nil
	}
	return agentdomain.StateSize(size), size, nil
}

func fileState(e configs.Extension) string {
	data, err := readPinned(e.Module)
	if errors.Is(err, fs.ErrNotExist) {
		return ", file missing"
	}
	if err != nil {
		return ", file unreadable: " + err.Error()
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != e.SHA256 {
		return ", file changed since pinned"
	}
	return ""
}

const maxPinnedBytes = 16 << 20

func readPinned(path string) (_ []byte, err error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(fd), path)
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	return io.ReadAll(io.LimitReader(f, maxPinnedBytes+1))
}
