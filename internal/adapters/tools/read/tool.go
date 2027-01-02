package read

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/adapters/hide"
	"github.com/bezmoradi/zest/internal/adapters/tools/toolinput"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	Name            = "read"
	maxInputBytes   = 64 << 10
	refusedPrefix   = "read refused: "
	failedPrefix    = "read failed: "
	openFlags       = os.O_RDONLY | syscall.O_NONBLOCK | syscall.O_NOFOLLOW
	inputSchema     = `{"type":"object","properties":{"path":{"type":"string"},"offset":{"type":"integer","minimum":1},"limit":{"type":"integer","minimum":1}},"required":["path"],"additionalProperties":false}`
	descriptionHead = "Reads one file or lists one folder. `path` is relative to the session root, or absolute. " +
		"Use it instead of cat, head, tail, sed -n or ls. " +
		"A text file comes back as numbered lines: each starts with its number and a tab, which aren't part of the file. "
	descriptionLimits = "At most %s and %d KiB come back per call, and a line over %s is cut and ends in %s. "
	descriptionTail   = "`offset` is the first line, counting from 1, and `limit` the number of lines; " +
		"a footer gives the line count and, when there is more, the offset to read on from. " +
		"A folder lists at most %d names, sorted, folders ending in /. " +
		"PNG, JPEG, GIF and WebP images come back as images; other binary files, named pipes, sockets and devices are refused. " +
		"Reads inside the project run without asking, except secret-looking names such as .env."
)

type Config struct {
	Sanitizer    contracts.Sanitizer
	SessionRoot  string
	Guarded      []string
	UserExcludes string
	Tracked      func(root string) ([]string, error)
	SavedOutput  func() string
	OldChat      func() string
	InsideOnly   string
	NeverAsks    string
	Images       conversation.ImageLimits
	MaxLines     int
	MaxLineChars int
	Secrets      func() []string
	Escapes      hide.Escapes
}

type Tool struct {
	cfg Config
}

var _ ports.Tool = (*Tool)(nil)

type input struct {
	Path   *string `json:"path"`
	Offset *int    `json:"offset"`
	Limit  *int    `json:"limit"`
}

func (c Config) keys() hide.Keys {
	return hide.Keys{Secrets: c.Secrets, Mark: domain.HiddenKey, Escapes: c.Escapes}
}

func New(cfg Config) (*Tool, error) {
	if cfg.Sanitizer == nil || cfg.Escapes == nil || cfg.SessionRoot == "" || cfg.SavedOutput == nil || cfg.OldChat == nil || cfg.Images.MaxBytes <= 0 || cfg.MaxLines <= 0 || cfg.MaxLineChars <= 0 {
		return nil, errors.New("read tool: sanitizer, escapes, session root, saved output folder, old chat folder, image limits or line limits not configured")
	}
	return &Tool{cfg: cfg}, nil
}

func (t *Tool) Name() string {
	return Name
}

func (t *Tool) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{
		ReadOnly:    true,
		Role:        conversation.RolePlanning,
		Name:        Name,
		Description: descriptionHead + fmt.Sprintf(descriptionLimits, domain.CountOf(t.cfg.MaxLines, "line", "lines"), maxTextBytes>>10, domain.CountOf(t.cfg.MaxLineChars, "character", "characters"), cutMarker) + fmt.Sprintf(descriptionTail, maxListed),
		InputSchema: []byte(inputSchema),
	}
}

func (t *Tool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	read, err := decode(raw)
	if err != nil {
		return domain.PreparedCall{}, err
	}
	if !filepath.IsAbs(read.Path) {
		read.Path = filepath.Join(t.cfg.SessionRoot, read.Path)
	}
	read.Path = filepath.Clean(read.Path)
	read.Shown = read.Path
	realRoot, err := filepath.EvalSymlinks(t.cfg.SessionRoot)
	if err != nil {
		return domain.PreparedCall{}, t.refused(read, fmt.Sprintf("the session root %s can't be resolved: %v", t.cfg.SessionRoot, err))
	}
	read.Shown = shownPath(t.cfg.SessionRoot, realRoot, read.Path)
	real, exists, err := resolve(read.Path)
	if err != nil {
		return domain.PreparedCall{}, t.refused(read, fmt.Sprintf("%s can't be reached: %v", read.Shown, unwrapPath(err)))
	}
	saved := t.savedOutput(real) || t.oldChat(real)
	if !saved && t.guarded(read.Path, real) {
		return domain.PreparedCall{}, t.refused(read, read.Shown+" is in Zest's own config and state folders, which hold its API key, its config and your sessions, so the read tool never reads it")
	}
	if ownProcess(read.Path, real) {
		return domain.PreparedCall{}, t.refused(read, read.Shown+ownProcessRefusal+", so the read tool never reads it")
	}
	if !exists {
		return domain.PreparedCall{}, t.refused(read, read.Shown+" does not exist"+"; search with name finds a file by name")
	}
	read.Real, read.Linked = real, linked(t.cfg.SessionRoot, realRoot, read.Path, real)
	_, inside := contain.Rel(realRoot, real)
	if !inside && !saved && t.cfg.InsideOnly != "" {
		return domain.PreparedCall{}, t.refused(read, read.Shown+" is outside the project, and "+t.cfg.InsideOnly)
	}
	if inside {
		info, problem := statInside(realRoot, real)
		if problem != "" {
			return domain.PreparedCall{}, t.refused(read, read.Shown+problem)
		}
		if hardLinked(info) {
			if t.cfg.InsideOnly != "" && !saved {
				return domain.PreparedCall{}, t.refused(read, read.Shown+hardLinkedOutside+", and "+t.cfg.InsideOnly)
			}
			inside, read.HardLinked = false, true
		}
		read.Dir = info.IsDir()
	}
	read.Location = permission.ReadLocation(inside, read.Path, read.Real)
	if !saved && t.cfg.NeverAsks != "" && read.Location == permission.LocationProtected {
		return domain.PreparedCall{}, t.refused(read, read.Shown+" has a secret-looking name, and "+t.cfg.NeverAsks+", so it can't read it")
	}
	return domain.PreparedCall{
		CallID: callID,
		Tool:   Name,
		Action: permission.Action{Kind: permission.ActionRead, Tool: Name, Read: read},
	}, nil
}

func decode(raw []byte) (permission.FileRead, error) {
	var in input
	if err := toolinput.Decode(raw, maxInputBytes, &in); err != nil {
		return permission.FileRead{}, err
	}
	switch {
	case in.Path == nil:
		return permission.FileRead{}, errors.New(`"path" is missing or null`)
	case strings.TrimSpace(*in.Path) == "":
		return permission.FileRead{}, errors.New(`"path" is empty`)
	case strings.ContainsRune(*in.Path, 0):
		return permission.FileRead{}, errors.New(`"path" contains a NUL character`)
	case in.Offset != nil && *in.Offset < 1:
		return permission.FileRead{}, errors.New(`"offset" counts lines from 1`)
	case in.Limit != nil && *in.Limit < 1:
		return permission.FileRead{}, errors.New(`"limit" must be at least 1`)
	}
	if err := toolinput.CheckPath(*in.Path); err != nil {
		return permission.FileRead{}, err
	}
	read := permission.FileRead{Path: *in.Path}
	if in.Offset != nil {
		read.Offset = *in.Offset
	}
	if in.Limit != nil {
		read.Limit = *in.Limit
	}
	return read, nil
}

func (t *Tool) Execute(ctx context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	if call.Action.Kind != permission.ActionRead || call.Action.Tool != Name {
		return domain.Outcome{}, fmt.Errorf("read tool: call %s is not a read", call.CallID)
	}
	read := call.Action.Read
	f, info, failure := t.open(read)
	if failure != "" {
		return t.failure(failure), nil
	}
	out := t.readOpen(ctx, f, info, read, hooks.Capture > 0)
	if t.oldChat(read.Real) {
		out = markedOld(out)
	}
	if err := f.Close(); err != nil && out.Status == domain.StatusCompleted {
		return t.failure(fmt.Sprintf("%s couldn't be closed: %v", read.Shown, err)), nil
	}
	return out, nil
}

func (t *Tool) readOpen(ctx context.Context, f *os.File, info fs.FileInfo, read permission.FileRead, raw bool) domain.Outcome {
	if info.IsDir() {
		return t.listing(ctx, f, read, raw)
	}
	return t.file(ctx, f, info, read, raw)
}

func (t *Tool) open(read permission.FileRead) (*os.File, fs.FileInfo, string) {
	real := read.Real
	now, err := filepath.EvalSymlinks(read.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil, read.Shown + " does not exist any more"
	case err != nil:
		return nil, nil, fmt.Sprintf("%s can't be reached: %v", read.Shown, unwrapPath(err))
	case now != real:
		return nil, nil, read.Shown + " changed after it was checked: it now leads somewhere else"
	}
	if read.Location == permission.LocationOutside {
		return openOutside(read.Shown, real)
	}
	realRoot, err := filepath.EvalSymlinks(t.cfg.SessionRoot)
	if err != nil {
		return nil, nil, fmt.Sprintf("the session root %s can't be resolved: %v", t.cfg.SessionRoot, err)
	}
	rel, inside := contain.Rel(realRoot, real)
	if !inside {
		return nil, nil, read.Shown + " changed after it was checked: it is no longer inside the project"
	}
	root, err := os.OpenRoot(realRoot)
	if err != nil {
		return nil, nil, fmt.Sprintf("the project folder can't be opened: %v", err)
	}
	f, info, failure := openChecked(read.Shown, root.Lstat, func() (*os.File, error) { return root.OpenFile(rel, openFlags, 0) }, rel)
	if err := root.Close(); err != nil && failure == "" {
		return nil, nil, fmt.Sprintf("the project folder couldn't be closed: %v; %s", err, closeAfter(f))
	}
	if failure == "" && hardLinked(info) {
		return nil, nil, read.Shown + " changed after it was checked: it" + hardLinkedOutside + "; " + closeAfter(f)
	}
	return f, info, failure
}

func openOutside(shown, real string) (*os.File, fs.FileInfo, string) {
	f, info, failure := openChecked(shown, os.Lstat, func() (*os.File, error) { return os.OpenFile(real, openFlags, 0) }, real)
	if failure != "" {
		return nil, nil, failure
	}
	now, err := filepath.EvalSymlinks(real)
	if err != nil || now != real {
		return nil, nil, shown + " changed while it was opened; " + closeAfter(f)
	}
	return f, info, ""
}

func openChecked(shown string, lstat func(string) (fs.FileInfo, error), open func() (*os.File, error), name string) (*os.File, fs.FileInfo, string) {
	before, err := lstat(name)
	if err != nil {
		return nil, nil, fmt.Sprintf("%s can't be read: %v", shown, unwrapPath(err))
	}
	if problem := kindProblem(before.Mode()); problem != "" {
		return nil, nil, shown + problem
	}
	f, err := open()
	if err != nil {
		return nil, nil, fmt.Sprintf("%s can't be opened: %v", shown, unwrapPath(err))
	}
	info, err := f.Stat()
	switch {
	case err != nil:
		return nil, nil, fmt.Sprintf("%s can't be read: %v; %s", shown, err, closeAfter(f))
	case kindProblem(info.Mode()) != "":
		return nil, nil, shown + kindProblem(info.Mode()) + "; " + closeAfter(f)
	case !os.SameFile(before, info):
		return nil, nil, shown + " changed while it was opened; " + closeAfter(f)
	}
	return f, info, ""
}

func closeAfter(f *os.File) string {
	if err := f.Close(); err != nil {
		return fmt.Sprintf("closing it failed too: %v", err)
	}
	return "nothing was read"
}

func statInside(realRoot, real string) (fs.FileInfo, string) {
	rel, _ := contain.Rel(realRoot, real)
	root, err := os.OpenRoot(realRoot)
	if err != nil {
		return nil, fmt.Sprintf(" can't be checked: the project folder can't be opened: %v", err)
	}
	info, err := root.Lstat(rel)
	if cerr := root.Close(); err == nil && cerr != nil {
		return nil, fmt.Sprintf(" can't be checked: the project folder couldn't be closed: %v", cerr)
	}
	if err != nil {
		return nil, fmt.Sprintf(" can't be checked: %v", unwrapPath(err))
	}
	return info, kindProblem(info.Mode())
}

func kindProblem(mode fs.FileMode) string {
	kind := "a special file"
	switch {
	case mode.IsRegular(), mode.IsDir():
		return ""
	case mode&fs.ModeNamedPipe != 0:
		kind = "a named pipe (FIFO)"
	case mode&fs.ModeSocket != 0:
		kind = "a socket"
	case mode&fs.ModeDevice != 0:
		kind = "a device"
	case mode&fs.ModeSymlink != 0:
		kind = "a symbolic link"
	}
	return " is " + kind + ", not a file or folder"
}

func (t *Tool) guarded(paths ...string) bool {
	if heldByName(t.cfg.Guarded, paths...) {
		return true
	}
	places := t.guardedPlaces()
	for _, p := range paths {
		for dir := p; ; dir = filepath.Dir(dir) {
			if info, err := os.Stat(dir); err == nil && sameAsAny(info, places) {
				return true
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	return false
}

func (t *Tool) guardedNames() []string {
	names := slices.Clone(t.cfg.Guarded)
	for _, place := range t.cfg.Guarded {
		if info, err := os.Stat(place); err != nil || info.IsDir() {
			continue
		}
		if named, ok := contain.RealPathOnDisk(place); ok && !slices.Contains(names, named) {
			names = append(names, named)
		}
	}
	return names
}

func heldByName(places []string, paths ...string) bool {
	for _, dir := range places {
		for _, p := range paths {
			if contain.WithinFold(dir, p) {
				return true
			}
		}
	}
	return false
}

func (t *Tool) guardedPlaces() []fs.FileInfo {
	var places []fs.FileInfo
	for _, dir := range t.cfg.Guarded {
		if info, err := os.Stat(dir); err == nil {
			places = append(places, info)
		}
	}
	return places
}

func sameAsAny(info fs.FileInfo, places []fs.FileInfo) bool {
	return slices.ContainsFunc(places, func(f fs.FileInfo) bool { return os.SameFile(info, f) })
}

func (t *Tool) savedOutput(real string) bool {
	return permission.SavedOutputIn(t.cfg.SavedOutput(), real)
}

func (t *Tool) oldChat(real string) bool {
	return permission.OldChatIn(t.cfg.OldChat(), real)
}

func markedOld(out domain.Outcome) domain.Outcome {
	if out.Status != domain.StatusCompleted {
		return out
	}
	out.Content = domain.OldChatLead + "\n" + out.Content + "\n" + domain.OldChatTrail
	if out.Raw != nil {
		out.Raw.Lead = domain.OldChatLead + "\n" + out.Raw.Lead
		out.Raw.Trail += "\n" + domain.OldChatTrail
	}
	return out
}

func resolve(path string) (string, bool, error) {
	real, err := filepath.EvalSymlinks(path)
	if err == nil {
		return real, true, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", false, err
	}
	rest := filepath.Base(path)
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		real, err := filepath.EvalSymlinks(dir)
		switch {
		case err == nil:
			return filepath.Join(real, rest), false, nil
		case !errors.Is(err, fs.ErrNotExist):
			return "", false, err
		case filepath.Dir(dir) == dir:
			return path, false, nil
		}
		rest = filepath.Join(filepath.Base(dir), rest)
	}
}

func linked(root, realRoot, path, real string) bool {
	if rel, ok := contain.Rel(root, path); ok {
		return filepath.Join(realRoot, rel) != real
	}
	return path != real
}

func shownPath(root, realRoot, path string) string {
	for _, base := range []string{root, realRoot} {
		if rel, ok := contain.Rel(base, path); ok {
			return rel
		}
	}
	return path
}

func unwrapPath(err error) error {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		return pathErr.Err
	}
	return err
}

func (t *Tool) refused(read permission.FileRead, text string) error {
	return &domain.RejectedError{
		Text:   t.cfg.Sanitizer.Sanitize(refusedPrefix + text),
		Reason: t.cfg.Sanitizer.Sanitize(text),
		Action: permission.Action{Kind: permission.ActionRead, Tool: Name, Read: read},
	}
}

func (t *Tool) failure(text string) domain.Outcome {
	return domain.Outcome{Status: domain.StatusFailed, Content: t.cfg.Sanitizer.Sanitize(failedPrefix + text), Summary: t.cfg.Sanitizer.Sanitize(text), IsError: true}
}

func cancelled() domain.Outcome {
	return domain.Outcome{Status: domain.StatusCancelled, Content: "cancelled: the run was cancelled while the file was read", IsError: true}
}
