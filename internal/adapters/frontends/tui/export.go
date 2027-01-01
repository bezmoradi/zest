package tui

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	exportMode       = 0o600
	exportFolderMode = 0o700
	exportExtension  = ".md"
)

var errNothingToExport = errors.New("nothing to export yet: this session has no prompt")

type folderError struct {
	path string
	err  error
}

func (e *folderError) Error() string {
	return "can't create the folder " + e.path + ": " + e.err.Error()
}

func (e *folderError) Unwrap() error {
	return e.err
}

func (m *model) exportCommand(typed string) {
	file := unquoted(strings.TrimSpace(typed))
	id := m.session.Info.ID
	name := filepath.Join(m.cfg.ExportFolder, "zest-"+id+exportExtension)
	if file != "" {
		inHome, err := fromHome(file)
		if err != nil {
			m.commitError("couldn't export the conversation: " + m.errorText(err))
			return
		}
		name = withExportExtension(inHome)
	}
	if strings.HasSuffix(name, string(os.PathSeparator)) {
		m.commitError(m.reveal(name) + " names a folder; `/export <file>` needs a file name")
		return
	}
	loaded, err := m.sessions.Transcript(id)
	if errors.Is(err, fs.ErrNotExist) {
		m.commitNothingToDo(errNothingToExport)
		return
	}
	if err != nil {
		m.commitError("couldn't export the conversation: " + m.errorText(err))
		return
	}
	if file == "" {
		if err := os.MkdirAll(m.cfg.ExportFolder, exportFolderMode); err != nil {
			err = &folderError{path: m.cfg.ExportFolder, err: m.cfg.PlainWrite(err)}
			m.commitError("couldn't export the conversation: " + m.errorText(err))
			return
		}
	}
	created, err := m.writeExport(name, markdown(loaded, m.cfg.Sanitizer, m.exportModelName))
	_, folderFailed := errors.AsType[*folderError](err)
	switch {
	case errors.Is(err, fs.ErrExist) && !folderFailed:
		m.commitError(m.reveal(name) + " already exists; `/export <file>` names another file")
	case err != nil:
		m.commitError("couldn't export the conversation: " + m.errorText(err))
	case created != "":
		m.commitDone([]cell{{"exported the conversation to ", asDetail}, {m.reveal(name), asValue | exact}, {"; created ", asDetail}, {m.reveal(created), asValue | exact}}, m.exportHolds())
	default:
		m.commitDone([]cell{{"exported the conversation to ", asDetail}, {m.reveal(name), asValue | exact}}, m.exportHolds())
	}
}

func unquoted(typed string) string {
	last := len(typed) - 1
	if last > 1 && typed[0] == typed[last] && (typed[0] == '"' || typed[0] == '\'') {
		return typed[1:last]
	}
	return typed
}

func fromHome(file string) (string, error) {
	rest, inHome := strings.CutPrefix(file+"/", "~/")
	if !inHome {
		return file, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding the home folder that ~ stands for: %w", err)
	}
	return strings.TrimRight(home, "/") + "/" + strings.TrimSuffix(rest, "/"), nil
}

func withExportExtension(name string) string {
	base := name[strings.LastIndexByte(name, os.PathSeparator)+1:]
	if base == "" || strings.HasPrefix(base, ".") || filepath.Ext(base) != "" {
		return name
	}
	return name + exportExtension
}

func (m *model) writeExport(name, content string) (string, error) {
	created, err := m.createFolders(name)
	if err == nil {
		err = m.writeNewFile(name, content)
	}
	if err != nil {
		return "", errors.Join(err, removeFolders(created))
	}
	if len(created) == 0 {
		return "", nil
	}
	return created[len(created)-1], nil
}

func (m *model) createFolders(name string) ([]string, error) {
	var created []string
	for i := 1; i < len(name); i++ {
		if name[i] != os.PathSeparator || name[i-1] == os.PathSeparator {
			continue
		}
		folder := name[:i]
		_, err := os.Lstat(folder)
		if err == nil {
			continue
		}
		if errors.Is(err, fs.ErrNotExist) {
			err = os.Mkdir(folder, exportFolderMode)
		}
		if err != nil {
			return created, &folderError{path: folder, err: m.cfg.PlainWrite(err)}
		}
		created = append(created, folder)
	}
	return created, nil
}

func removeFolders(created []string) error {
	var errs []error
	for _, folder := range slices.Backward(created) {
		if err := os.Remove(folder); err != nil {
			errs = append(errs, fmt.Errorf("removing the folder it created: %w", err))
		}
	}
	return errors.Join(errs...)
}

func (m *model) writeNewFile(name, content string) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, exportMode)
	if err != nil {
		return m.cantWrite(name, err)
	}
	_, werr := f.WriteString(content)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		if rerr := os.Remove(name); rerr != nil {
			return errors.Join(m.cantWrite(name, err), fmt.Errorf("removing the incomplete file: %w", rerr))
		}
		return m.cantWrite(name, err)
	}
	return nil
}

func (m *model) cantWrite(name string, err error) error {
	return fmt.Errorf("can't write %s: %w", name, m.cfg.PlainWrite(err))
}

func markdown(l session.Loaded, s contracts.Sanitizer, modelName func(string) string) string {
	var b strings.Builder
	h := l.Header
	code := codeOf(s)
	fmt.Fprintf(&b, "# Zest session %s\n\n", s.Reveal(h.SessionID))
	fmt.Fprintf(&b, "- Folder: %s\n", code(h.Root))
	fmt.Fprintf(&b, "- Model: %s\n", inOneLine(s.Sanitize(modelName(h.Model))))
	fmt.Fprintf(&b, "- Started: %s\n", h.Created.UTC().Format(time.RFC3339))
	current := h.Model
	for _, e := range l.Entries {
		if e.ParentCallID != "" {
			continue
		}
		switch e.Type {
		case session.RecordUserMessage:
			if e.Note != "" {
				section(&b, "## Zest", s.Sanitize(conversation.WithoutTagLines(e.Note)))
			}
			section(&b, "## You", s.Sanitize(e.Prompt(instructions.StripBlocks)))
			for _, img := range e.Images {
				section(&b, "", fmt.Sprintf("*Attached image %s (%s, %s).*", code(img.Name), inOneLine(s.Sanitize(img.MediaType)), conversation.FormatSize(len(img.Data))))
			}
		case session.RecordAssistantMessage:
			if e.Assistant.Kept {
				heading, text := "## "+inOneLine(s.Sanitize(modelName(current))), s.Sanitize(assistantText(e.Assistant.Message))
				if text == "" && len(e.Assistant.Message.ToolCalls()) > 0 {
					fmt.Fprintf(&b, "\n%s\n", heading)
				}
				section(&b, heading, text)
			}
		case session.RecordToolRequested:
			writeCall(&b, e.Action, s)
		case session.RecordToolRejected, session.RecordNotRun, session.RecordToolCompleted:
			writeResult(&b, e.Result, s)
		case session.RecordRecovery:
			if !e.Recovery.Pending {
				writeResult(&b, e.Recovery.Result, s)
			}
		case session.RecordCompaction:
			if e.Assistant.Kept {
				section(&b, "", "*The conversation was compacted here.*")
			}
		case session.RecordUserCommand:
			b.WriteString("\n## You ran\n")
			fence(&b, "sh", "", s.Reveal(e.OwnCommand.Command))
			writeResult(&b, e.OwnCommand.Result, s)
		case session.RecordHookRun:
			if strings.TrimSpace(e.Text) != "" {
				b.WriteString("\n## Hook\n")
				fence(&b, "text", "", s.Sanitize(e.Text))
			}
		case session.RecordOutputLimitContinue, session.RecordLimitSummary:
			section(&b, "## Zest", s.Sanitize(e.Text))
		case session.RecordModelChanged:
			current = e.Model
			section(&b, "", "*The model changed to "+inOneLine(s.Sanitize(modelName(e.Model)))+".*")
		case session.RecordRunCancelled:
			section(&b, "", "*Stopped.*")
		case session.RecordRunFailed:
			section(&b, "", "*The run failed ("+inOneLine(s.Sanitize(e.End.Reason))+"): "+inOneLine(s.Sanitize(e.End.Message))+"*")
		}
	}
	return b.String()
}

func assistantText(msg conversation.Message) string {
	var parts []string
	for _, block := range msg.Blocks {
		if block.Kind == conversation.BlockText && strings.TrimSpace(block.Text) != "" {
			parts = append(parts, strings.Trim(block.Text, "\n"))
		}
	}
	return strings.Join(parts, "\n\n")
}

func section(b *strings.Builder, heading, body string) {
	if strings.TrimSpace(body) == "" {
		return
	}
	b.WriteString("\n")
	if heading != "" {
		b.WriteString(heading + "\n\n")
	}
	b.WriteString(strings.TrimRight(body, "\n") + "\n")
}

func codeOf(s contracts.Sanitizer) func(string) string {
	return func(text string) string { return agentdomain.CodeSpan(s.RevealLine(text)) }
}

func inOneLine(text string) string {
	return strings.Join(strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' }), " ")
}

func writeCall(b *strings.Builder, a session.Action, s contracts.Sanitizer) {
	code := codeOf(s)
	tool := inOneLine(s.Reveal(a.Tool))
	switch a.Kind {
	case session.ActionEdit:
		fmt.Fprintf(b, "\n**%s** %s\n", tool, code(a.Path))
		fence(b, "", "Old text:", s.Reveal(a.OldText))
		fence(b, "", "New text:", s.Reveal(a.NewText))
		return
	case session.ActionSkill:
		fmt.Fprintf(b, "\n**%s** %s\n", tool, strings.TrimSpace(code(a.Skill)+" "+code(a.File)))
		return
	case session.ActionRead:
		fmt.Fprintf(b, "\n**%s** %s%s\n", tool, code(a.Path), readRange(a))
		return
	case session.ActionShell:
		fmt.Fprintf(b, "\n**%s** %s\n", tool, code(a.ShellID))
		return
	case session.ActionExplore:
		fmt.Fprintf(b, "\n%s\n", strings.TrimSpace("**"+tool+"** "+code(exportHelperLabel(a))))
		if a.Question != "" {
			fence(b, "", "", s.Sanitize(a.Question))
		}
		return
	case session.ActionQuestion:
		lines := []string{a.Question}
		for _, c := range a.Choices {
			lines = append(lines, "- "+permission.QuestionChoice{Text: c.Text, Detail: c.Detail}.Line())
		}
		fmt.Fprintf(b, "\n**%s**\n", tool)
		fence(b, "", "", s.Sanitize(strings.Join(lines, "\n")))
		return
	case session.ActionNotes:
		fmt.Fprintf(b, "\n**%s** updated the session notes\n", tool)
		return
	case session.ActionBuild:
		tasks := make([]permission.BuildTask, 0, len(a.Tasks))
		for _, t := range a.Tasks {
			tasks = append(tasks, permission.BuildTask{ID: t.ID, Task: t.Task, DoneWhen: t.DoneWhen})
		}
		fmt.Fprintf(b, "\n**%s**\n", tool)
		fence(b, "", "", s.Sanitize(agentdomain.BuilderHandoff(a.Question, tasks)))
		return
	case session.ActionBuildMessage:
		fmt.Fprintf(b, "\n**%s**\n", tool)
		fence(b, "", "", s.Sanitize(a.Question))
		return
	case session.ActionBuildReport:
		fmt.Fprintf(b, "\n**%s**\n", tool)
		return
	case session.ActionBuildDiff:
		fmt.Fprintf(b, "\n**%s** %s\n", tool, code(a.Path))
		return
	case session.ActionToolbox:
		lookup := permission.ToolboxLookup{Operation: a.Operation, Query: a.Pattern, Group: a.Server, Tool: a.Name, Shown: a.Name, Page: a.Offset}
		fmt.Fprintf(b, "\n**%s** %s\n", tool, code(lookup.Describe()))
		return
	case session.ActionSearch:
		query := permission.SearchQuery{Pattern: a.Pattern, Name: a.Name}
		fmt.Fprintf(b, "\n**%s** %s\n", tool, code(query.Describe(a.Path)))
		return
	}
	if a.Kind == session.ActionExtension {
		fmt.Fprintf(b, "\n**%s** (extension %s, tool %s)\n", tool, code(a.Server), code(a.Name))
		fence(b, "json", "", s.Reveal(a.Args))
		return
	}
	if a.Kind == session.ActionMCP {
		fmt.Fprintf(b, "\n**%s** (MCP server %s, tool %s)\n", tool, code(a.Server), code(a.Name))
		fence(b, "json", "", s.Reveal(a.Args))
		return
	}
	fmt.Fprintf(b, "\n**%s**\n", tool)
	fence(b, "sh", "", s.Reveal(a.Command))
}

func readRange(a session.Action) string {
	if a.Offset == 0 && a.Limit == 0 {
		return ""
	}
	return ", " + permission.FileRead{Offset: a.Offset, Limit: a.Limit}.Range()
}

func writeResult(b *strings.Builder, r session.Result, s contracts.Sanitizer) {
	status := r.Status.Words()
	if r.HasExitCode {
		status += fmt.Sprintf(", exit %d", r.ExitCode)
	}
	if r.NotRun != "" {
		status += " (" + inOneLine(s.Sanitize(r.NotRun)) + ")"
	}
	if r.Truncated {
		status += ", output truncated"
	}
	fmt.Fprintf(b, "\nResult: %s\n", status)
	if r.Content != "" {
		fence(b, "text", "", s.Sanitize(r.Content))
	}
}

func fence(b *strings.Builder, lang, label, body string) {
	if label != "" {
		b.WriteString("\n" + label + "\n")
	}
	marks := "```"
	for strings.Contains(body, marks) {
		marks += "`"
	}
	fmt.Fprintf(b, "\n%s%s\n%s\n%s\n", marks, lang, strings.TrimRight(body, "\n"), marks)
}

var exportHelperOps = map[string]permission.HelperOp{
	session.HelperFollowUp: permission.HelperFollowUp,
	session.HelperClose:    permission.HelperClose,
}

func exportHelperLabel(a session.Action) string {
	if a.Helper == "" {
		return ""
	}
	return permission.HelperLabel(a.Helper, exportHelperOps[a.Operation])
}

func (m *model) exportHolds() []cell {
	return []cell{{"it holds your messages, command output and file contents", asDetail}}
}
