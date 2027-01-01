package edit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	udiff "github.com/aymanbagabas/go-udiff"

	"github.com/bezmoradi/zest/internal/adapters/tools/toolinput"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	executionports "github.com/bezmoradi/zest/internal/core/execution/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	Name            = "edit"
	maxInputBytes   = 2 << 20
	maxFileBytes    = 1 << 20
	writeBits       = 0o222
	diffHeaderLines = 2
	failedPrefix    = "edit failed, nothing written: "
	inputSchema     = `{"type":"object","properties":{"path":{"type":"string"},"old_text":{"type":"string"},"new_text":{"type":"string"}},"required":["path","old_text","new_text"],"additionalProperties":false}`
)

var description = fmt.Sprintf("Edits one text file by exact replacement. `path` is relative to the session root, or absolute. "+
	"With a non-empty `old_text`, the file must contain `old_text` exactly once, and that occurrence is replaced by `new_text`; "+
	"include enough surrounding text to make it unique, and copy it exactly, whitespace included. "+
	"To add text at the end of a file, give its last lines as `old_text` and the same lines followed by the new text as `new_text`; never append with bash, such as `cat >>`, `tee -a` or `sed -i`, since that skips this tool's checks and its diff, unless the user asks for that very command. "+
	"With an empty `old_text`, a new file is created with `new_text` as its content, along with missing parent folders; the file must not exist yet, or be empty. "+
	"Files over %d MiB, files with NUL bytes or invalid UTF-8, files with more than one hard link, symbolic links and anything that isn't a regular file are refused. "+
	"A file with CRLF line breaks keeps them: write plain \\n in `old_text` and `new_text`. "+
	"The file's permissions are kept, except setuid and setgid. "+
	"A file outside the session root, one with a secret-looking name such as .env, and one in Zest's own folders aren't read until the edit is approved.",
	maxFileBytes>>20)

type Config struct {
	Files       executionports.FileEditor
	Sanitizer   contracts.Sanitizer
	SessionRoot string
	Guarded     []string
	ZestFolders []string
}

type Tool struct {
	cfg Config
}

var _ ports.Tool = (*Tool)(nil)

type input struct {
	Path    *string `json:"path"`
	OldText *string `json:"old_text"`
	NewText *string `json:"new_text"`
}

func New(cfg Config) *Tool {
	return &Tool{cfg: cfg}
}

func (t *Tool) Name() string {
	return Name
}

func (t *Tool) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{
		Name:        Name,
		Description: description,
		InputSchema: []byte(inputSchema),
		Native:      conversation.NativeTextEditor,
	}
}

func (t *Tool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	if t.cfg.Files == nil || t.cfg.Sanitizer == nil {
		return domain.PreparedCall{}, errors.New("edit tool: file editor or sanitizer not configured")
	}
	path, oldText, newText, err := decode(raw)
	if err != nil {
		return domain.PreparedCall{}, err
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(t.cfg.SessionRoot, path)
	}
	path = filepath.Clean(path)
	change := permission.EditChange{Path: path, Create: oldText == "", OldText: oldText, NewText: newText}
	change.Added, change.Removed = replacedLines(oldText, newText)
	loc, err := t.cfg.Files.Locate(t.cfg.SessionRoot, path)
	if err != nil {
		return domain.PreparedCall{}, t.refused(change, fmt.Sprintf("couldn't check where %s is: %v", path, err))
	}
	change.Path = loc.Path
	call := domain.PreparedCall{CallID: callID, Tool: Name, Edit: execution.EditPlan{Location: loc}}
	if !loc.Inside {
		change.Location = permission.LocationOutside
		change.Target = linkTarget(loc.Path)
		if change.ReadOnly, err = readOnlyFile(loc.Path); err != nil {
			return domain.PreparedCall{}, t.refused(change, fmt.Sprintf("couldn't check whether %s is read-only: %v", path, err))
		}
		call.Action = permission.Action{Kind: permission.ActionEdit, Tool: Name, Edit: change}
		return call, nil
	}
	change.Location = permission.LocationInside
	realRoot, err := filepath.EvalSymlinks(t.cfg.SessionRoot)
	if err != nil {
		return domain.PreparedCall{}, t.refused(change, fmt.Sprintf("couldn't check where %s leads: %v", path, err))
	}
	resolved := filepath.Join(realRoot, loc.Resolved)
	protected, err := t.protected(loc, realRoot)
	if err == nil && !protected {
		protected, err = t.inAny(loc, t.cfg.Guarded)
	}
	own := false
	if err == nil {
		own, err = t.inAny(loc, t.cfg.ZestFolders)
	}
	if err != nil {
		return domain.PreparedCall{}, t.refused(change, fmt.Sprintf("couldn't check whether %s is protected: %v", path, err))
	}
	unread := own || permission.SecretName(loc.Path) || permission.SecretName(resolved)
	if protected || unread {
		change.Location = permission.LocationProtected
	}
	if loc.Resolved != loc.Rel {
		change.Target = resolved
	}
	if unread {
		if change.ReadOnly, err = readOnlyFile(loc.Path); err != nil {
			return domain.PreparedCall{}, t.refused(change, fmt.Sprintf("couldn't check whether %s is read-only: %v", path, err))
		}
		call.Action = permission.Action{Kind: permission.ActionEdit, Tool: Name, Edit: change}
		return call, nil
	}
	plan, failure := t.plan(loc, oldText, newText)
	if failure != "" {
		return domain.PreparedCall{}, t.refused(change, failure)
	}
	change.Create = plan.Expect.Kind == execution.FileMissing
	change.ReadOnly = !change.Create && readOnly(plan.Expect.Mode)
	change.Diff = udiff.Unified(loc.Path, loc.Path, string(plan.Expect.Content), string(plan.Content))
	change.Added, change.Removed = changedLines(string(plan.Expect.Content), string(plan.Content))
	call.Action = permission.Action{Kind: permission.ActionEdit, Tool: Name, Edit: change}
	call.Edit = plan
	return call, nil
}

func replacedLines(oldText, newText string) (added, removed int) {
	if oldText != "" {
		oldText, newText = oldText+"\n", newText+"\n"
	}
	return changedLines(oldText, newText)
}

func changedLines(before, after string) (added, removed int) {
	for i, line := range strings.Split(udiff.Unified("", "", before, after), "\n") {
		switch {
		case i < diffHeaderLines:
		case strings.HasPrefix(line, "+"):
			added++
		case strings.HasPrefix(line, "-"):
			removed++
		}
	}
	return added, removed
}

func readOnly(mode fs.FileMode) bool {
	return mode.Perm()&writeBits == 0
}

func readOnlyFile(path string) (bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.Mode().IsRegular() && readOnly(info.Mode()), nil
}

func decode(raw []byte) (string, string, string, error) {
	var in input
	if err := toolinput.Decode(raw, maxInputBytes, &in); err != nil {
		return "", "", "", err
	}
	fields := []struct {
		name  string
		value *string
	}{{"path", in.Path}, {"old_text", in.OldText}, {"new_text", in.NewText}}
	for _, f := range fields {
		if f.value == nil {
			return "", "", "", fmt.Errorf("%q is missing or null", f.name)
		}
		if strings.ContainsRune(*f.value, 0) {
			return "", "", "", fmt.Errorf("%q contains a NUL character", f.name)
		}
	}
	if strings.TrimSpace(*in.Path) == "" {
		return "", "", "", errors.New(`"path" is empty`)
	}
	if err := toolinput.CheckPath(*in.Path); err != nil {
		return "", "", "", err
	}
	return *in.Path, conversation.UnmarkTags(*in.OldText), conversation.UnmarkTags(*in.NewText), nil
}

func (t *Tool) plan(loc execution.FileLocation, oldText, newText string) (execution.EditPlan, string) {
	path := loc.Path
	state, err := t.cfg.Files.Read(loc, maxFileBytes)
	if err != nil {
		return execution.EditPlan{}, fmt.Sprintf("%s can't be read: %v", path, err)
	}
	if oldText == "" && state.Kind == execution.FileMissing {
		if len(newText) > maxFileBytes {
			return execution.EditPlan{}, fmt.Sprintf("%s would be larger than %d MiB", path, maxFileBytes>>20)
		}
		return execution.EditPlan{Location: loc, Expect: state, Content: []byte(newText)}, ""
	}
	switch state.Kind {
	case execution.FileMissing:
		return execution.EditPlan{}, path + " does not exist"
	case execution.FileSymlink:
		return execution.EditPlan{}, fmt.Sprintf("%s is a symbolic link to %s; edit the target instead", path, state.LinkTarget)
	case execution.FileOther:
		return execution.EditPlan{}, path + " is not a regular file"
	}
	mark, content := cutMark(state.Content)
	oldText, newText = strings.TrimPrefix(oldText, mark), strings.TrimPrefix(newText, mark)
	switch {
	case state.TooLarge:
		return execution.EditPlan{}, fmt.Sprintf("%s is larger than %d MiB", path, maxFileBytes>>20)
	case state.Links > 1 && slices.Contains(strings.Split(filepath.ToSlash(path), "/"), "node_modules"):
		return execution.EditPlan{}, fmt.Sprintf("%s has %d hard links, so other projects may share it through a package manager's store, and changing it would change it there too; change the project's own code, or patch the package with the package manager instead", path, state.Links)
	case state.Links > 1:
		return execution.EditPlan{}, fmt.Sprintf("%s has %d hard links, and an edit replaces the file with a new one, which would leave the other names with the old text; change it in place with a bash command instead", path, state.Links)
	case oldText == "" && content != "":
		return execution.EditPlan{}, path + " already exists; to change it, give old_text from its content"
	case oldText == "":
		if len(mark)+len(newText) > maxFileBytes {
			return execution.EditPlan{}, fmt.Sprintf("%s would be larger than %d MiB", path, maxFileBytes>>20)
		}
		return execution.EditPlan{Location: loc, Expect: state, Content: []byte(mark + newText)}, ""
	case bytes.IndexByte(state.Content, 0) >= 0:
		return execution.EditPlan{}, path + " contains NUL bytes"
	case !utf8.Valid(state.Content):
		return execution.EditPlan{}, path + " is not valid UTF-8"
	}
	replaced, found := replaceIn(content, oldText, newText)
	switch found {
	case fitsOnce:
	case fitsNothing:
		return execution.EditPlan{}, fmt.Sprintf("old_text matched nothing in %s; read it again and copy old_text exactly, without the line numbers read adds", path)
	case fitsMore:
		return execution.EditPlan{}, fmt.Sprintf("old_text matched more than once in %s; add nearby lines to old_text so it matches once", path)
	case fitsMixed:
		return execution.EditPlan{}, fmt.Sprintf(`old_text matched one place in %s, but that place mixes both kinds of line break, \n and \r\n, so new_text can't get the right ones; edit fewer lines at a time`, path)
	}
	result := mark + replaced
	if len(result) > maxFileBytes {
		return execution.EditPlan{}, fmt.Sprintf("%s would be larger than %d MiB", path, maxFileBytes>>20)
	}
	return execution.EditPlan{Location: loc, Expect: state, Content: []byte(result)}, ""
}

func (t *Tool) Execute(ctx context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	if t.cfg.Files == nil || t.cfg.Sanitizer == nil {
		return domain.Outcome{}, errors.New("edit tool: file editor or sanitizer not configured")
	}
	if call.Action.Kind != permission.ActionEdit || call.Action.Tool != Name {
		return domain.Outcome{}, fmt.Errorf("edit tool: call %s is not an edit", call.CallID)
	}
	change := call.Action.Edit
	plan := call.Edit
	if plan.Location.Path != change.Path {
		return domain.Outcome{}, fmt.Errorf("edit tool: call %s has no plan for %s", call.CallID, change.Path)
	}
	if !plan.Planned() {
		var failure string
		if plan, failure = t.plan(plan.Location, change.OldText, change.NewText); failure != "" {
			return t.failure(failure), nil
		}
	}
	if ctx.Err() != nil {
		return domain.Outcome{Status: domain.StatusCancelled, Content: "cancelled: the run was cancelled before the edit was written", IsError: true}, nil
	}
	sum := sha256.Sum256(plan.Content)
	hashes := domain.EditHashes{Before: plan.Expect.SHA256, After: hex.EncodeToString(sum[:])}
	if hooks.Writing != nil {
		if err := hooks.Writing(hashes); err != nil {
			return domain.Outcome{}, fmt.Errorf("edit tool: %w", err)
		}
	}
	notes, err := t.cfg.Files.Write(plan, execution.TempTag(call.CallID))
	if err != nil {
		if errors.Is(err, execution.ErrFileChanged) {
			return t.failure(change.Path + " changed after the edit was shown for approval"), nil
		}
		return t.failure(fmt.Sprintf("%s can't be written: %v", change.Path, err)), nil
	}
	shown := change.Path
	if plan.Location.Inside {
		shown = filepath.ToSlash(plan.Location.Rel)
	}
	text := fmt.Sprintf("edited %s: replaced 1 occurrence", shown)
	switch {
	case plan.Expect.Kind == execution.FileMissing:
		text = "created " + shown
	case change.OldText == "":
		text = fmt.Sprintf("edited %s: wrote new_text into the empty file", shown)
	}
	for _, note := range notes {
		text += "; " + note
	}
	sinceEdit := func() string { return t.sinceEdit(plan.Location, shown, hashes.After) }
	return domain.Outcome{Status: domain.StatusCompleted, Content: t.cfg.Sanitizer.Sanitize(text), SinceEdit: sinceEdit}, nil
}

func (t *Tool) sinceEdit(loc execution.FileLocation, shown, written string) string {
	state, err := t.cfg.Files.Read(loc, maxFileBytes)
	switch {
	case err != nil:
		return t.cfg.Sanitizer.Sanitize(fmt.Sprintf("%s can't be read after the after_tool hooks ran (%v), so they may have changed it: read it before you edit it again", shown, err))
	case state.Kind == execution.FileMissing:
		return t.cfg.Sanitizer.Sanitize(shown + " was removed while the after_tool hooks ran, so your edit is gone")
	case state.Kind != execution.FileRegular || state.SHA256 != written:
		return t.cfg.Sanitizer.Sanitize(shown + " changed again while the after_tool hooks ran, as a formatter does, so it isn't as you wrote it: read it before you edit it again")
	}
	return ""
}

func (t *Tool) failed(text string) string {
	return t.cfg.Sanitizer.Sanitize(failedPrefix + text)
}

func (t *Tool) refused(change permission.EditChange, text string) error {
	return &domain.RejectedError{
		Text:   t.failed(text),
		Reason: t.cfg.Sanitizer.Sanitize(text),
		Action: permission.Action{Kind: permission.ActionEdit, Tool: Name, Edit: change},
	}
}

func (t *Tool) failure(text string) domain.Outcome {
	return domain.Outcome{Status: domain.StatusFailed, Content: t.failed(text), Summary: t.cfg.Sanitizer.Sanitize(text), IsError: true}
}

func linkTarget(path string) string {
	dir, rest := filepath.Dir(path), filepath.Base(path)
	for {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			if target := filepath.Join(real, rest); target != path {
				return target
			}
			return ""
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		rest = filepath.Join(filepath.Base(dir), rest)
		dir = parent
	}
}
