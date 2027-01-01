package print

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type Config struct {
	Stdout    io.Writer
	Stderr    io.Writer
	Sanitizer contracts.Sanitizer
	Config    string
	ForModel  bool
}

type Sink struct {
	cfg        Config
	root       string
	final      string
	edits      map[string]permission.EditChange
	started    string
	repeated   map[string]string
	afterHooks map[string][]string
	deniedIDs  map[string]bool
	blocked    map[string]bool
	advised    map[string]bool
	reviewed   domain.PanelProgress
}

var _ ports.EventSink = (*Sink)(nil)

func New(cfg Config) *Sink {
	return &Sink{cfg: cfg, edits: map[string]permission.EditChange{}, repeated: map[string]string{}, afterHooks: map[string][]string{}, deniedIDs: map[string]bool{}, blocked: map[string]bool{}, advised: map[string]bool{}}
}

func (s *Sink) Emit(ev domain.Event) error {
	if ev.ParentCallID != "" {
		return s.builderEvent(ev)
	}
	return s.event(ev, s.progress)
}

func (s *Sink) builderEvent(ev domain.Event) error {
	switch ev.Kind {
	case domain.EventAssistantText, domain.EventUserMessage, domain.EventRunEnd:
		return nil
	}
	return s.event(ev, func(line string) error {
		return s.progress("  " + strings.ReplaceAll(line, "\n", "\n  "))
	})
}

func (s *Sink) event(ev domain.Event, progress func(string) error) error {
	switch ev.Kind {
	case domain.EventSessionStarted:
		s.root = ev.Session.Root
	case domain.EventUserMessage:
		s.started = ev.Skill
		if ev.Skill != "" {
			return progress("» loaded skill " + s.exact(ev.Skill))
		}
	case domain.EventAssistantText:
		s.final = ev.Text
	case domain.EventActionRequested, domain.EventActionRefused:
		if ev.Action.Kind == permission.ActionEdit {
			s.edits[ev.CallID] = ev.Action.Edit
		}
		if s.loadsAgain(ev) {
			s.repeated[ev.CallID] = s.requested(ev.Action)
			return nil
		}
		return progress(s.requested(ev.Action))
	case domain.EventDecision:
		if !ev.Decision.Allowed && ev.Decision.Source != permission.SourceCancelled {
			s.deniedIDs[ev.CallID] = true
			if err := s.showRepeated(ev.CallID, progress); err != nil {
				return err
			}
			line := s.denied(ev)
			delete(s.blocked, ev.CallID)
			return progress(line + s.kindAdvice(ev.Decision.Asked.Name()))
		}
	case domain.EventActionResult:
		if s.deniedIDs[ev.CallID] && ev.Outcome.Status == domain.StatusNotRun && (ev.Outcome.NotRun == domain.NotRunDenied || ev.Outcome.NotRun == domain.NotRunNoChannel) {
			delete(s.deniedIDs, ev.CallID)
			return s.flushAfterHooks(ev.CallID, progress)
		}
		if _, ok := s.repeated[ev.CallID]; ok && ev.Outcome.Status == domain.StatusCompleted && !ev.Outcome.IsError {
			delete(s.repeated, ev.CallID)
			return nil
		}
		if err := s.showRepeated(ev.CallID, progress); err != nil {
			return err
		}
		line := s.result(ev.Outcome)
		if change, ok := s.edits[ev.CallID]; ok {
			line = s.editResult(ev.Outcome, change)
			delete(s.edits, ev.CallID)
		}
		if err := progress("  " + line); err != nil {
			return err
		}
		if r := ev.Outcome.Report; r != nil {
			if err := progress(s.report(r)); err != nil {
				return err
			}
		}
		return s.flushAfterHooks(ev.CallID, progress)
	case domain.EventHookRun:
		if ev.Hook.NothingToSay() {
			return nil
		}
		if err := s.showRepeated(ev.Hook.CallID, progress); err != nil {
			return err
		}
		line := "⚑ hook " + string(ev.Hook.Hook.Event) + ": " + s.line(ev.Hook.Hook.Line()) + "\n  " + s.cfg.Sanitizer.Sanitize(ev.Hook.Summary())
		if ev.Hook.Hook.Event == domain.HookAfterTool && ev.Hook.CallID != "" {
			s.afterHooks[ev.Hook.CallID] = append(s.afterHooks[ev.Hook.CallID], line)
			return nil
		}
		return progress(line)
	case domain.EventExtensionRun:
		if !ev.Extension.Drawn() {
			return nil
		}
		if ev.Extension.Status == domain.RunBlocked {
			s.blocked[ev.CallID] = true
		}
		return progress("⚑ " + s.cfg.Sanitizer.Sanitize(ev.Extension.Line()))
	case domain.EventDoorLine:
		return progress("⚑ " + s.cfg.Sanitizer.Sanitize(ev.Door.Text))
	case domain.EventNotice:
		line := "zest: " + s.cfg.Sanitizer.Sanitize(ev.Text)
		if _, held := s.afterHooks[ev.CallID]; held && ev.CallID != "" {
			s.afterHooks[ev.CallID] = append(s.afterHooks[ev.CallID], line)
			return nil
		}
		return progress(line)
	case domain.EventWaiting:
		return progress("zest: " + domain.WaitNotice(ev.Wait.Cause, ev.Wait.For))
	case domain.EventHelpersWaiting:
		return progress("zest: " + domain.HelpersWaitingNotice(ev.HelpersLeft))
	case domain.EventOutputLimitContinue:
		return progress("zest: " + ev.Continue.Notice())
	case domain.EventWeb:
		return progress(s.web(ev))
	case domain.EventPanel:
		return s.review(ev.Panel)
	case domain.EventRunEnd:
		for _, id := range slices.Sorted(maps.Keys(s.afterHooks)) {
			if err := s.flushAfterHooks(id, progress); err != nil {
				return err
			}
		}
		return s.end(ev.End)
	}
	return nil
}

func (s *Sink) flushAfterHooks(callID string, progress func(string) error) error {
	lines := s.afterHooks[callID]
	delete(s.afterHooks, callID)
	for _, line := range lines {
		if err := progress(line); err != nil {
			return err
		}
	}
	return nil
}

func (s *Sink) requested(a permission.Action) string {
	switch a.Kind {
	case permission.ActionEdit:
		return "✎ " + s.editPath(a.Edit)
	case permission.ActionSkill:
		return "» skill " + strings.TrimSpace(s.line(a.Skill.Name)+" "+s.line(a.Skill.File))
	case permission.ActionMCP:
		return "❖ " + s.exact(a.MCP.Server) + " · " + s.exact(a.MCP.Tool) + " " + strings.ReplaceAll(s.exact(a.MCP.Arguments), "\n", " ")
	case permission.ActionExtension:
		return "❖ extension " + s.exact(a.Extension.Entry) + " · " + s.exact(a.Extension.Tool) + " " + strings.ReplaceAll(s.exact(a.Extension.Input), "\n", " ")
	case permission.ActionRead:
		return "» read " + s.line(a.Read.Shown)
	case permission.ActionShell:
		return "» " + a.Tool + " " + s.line(a.Shell.ID)
	case permission.ActionExplore:
		return strings.TrimSpace("» " + a.HelperLabel() + " " + strings.ReplaceAll(s.exact(a.Question), "\n", " "))
	case permission.ActionNotes:
		return "» notes"
	case permission.ActionBuild:
		return "⊞ build " + s.firstLine(a.Task)
	case permission.ActionBuildMessage:
		return "» build_message " + s.firstLine(a.Task)
	case permission.ActionBuildDiff:
		return strings.TrimSpace("» build_diff " + s.line(a.DiffPath))
	case permission.ActionBuildReport:
		return "» build_report"
	case permission.ActionToolbox:
		return "» " + s.exact(a.Toolbox.Describe())
	case permission.ActionSearch:
		return "» search " + s.line(a.Search.Describe(a.Read.Shown))
	case permission.ActionCommand:
		line := "► " + strings.ReplaceAll(s.exact(a.Command), "\n", "\n> ")
		if a.Background {
			line += "\n  (in the background)"
		}
		return line
	}
	return "» " + s.line(a.Tool)
}

func (s *Sink) loadsAgain(ev domain.Event) bool {
	skill := ev.Action.Skill
	return ev.Kind == domain.EventActionRequested && ev.ParentCallID == "" && ev.Action.Kind == permission.ActionSkill && skill.File == "" && s.started != "" && skill.Name == s.started
}

func (s *Sink) showRepeated(callID string, progress func(string) error) error {
	line, ok := s.repeated[callID]
	if !ok {
		return nil
	}
	delete(s.repeated, callID)
	return progress(line)
}

func (s *Sink) editPath(change permission.EditChange) string {
	if change.Location == permission.LocationOutside {
		if change.Target != "" {
			return s.line(change.Path) + " (leads to " + s.line(change.Target) + ")"
		}
		return s.line(change.Path)
	}
	rel, inside := strings.CutPrefix(change.Path, filepath.Clean(s.root)+string(filepath.Separator))
	if s.root == "" || !inside {
		return s.line(change.Path)
	}
	return s.line(rel)
}

func (s *Sink) editResult(o domain.Outcome, change permission.EditChange) string {
	if o.Status != domain.StatusCompleted || o.IsError {
		return strings.Replace(s.result(o), s.cfg.Sanitizer.Sanitize(change.Path), "the file", 1)
	}
	added, removed := change.Added, change.Removed
	switch {
	case change.Create && added == 0:
		return "created · empty"
	case change.Create:
		return "created · " + countedLines(added)
	case removed == 0:
		return "edited · " + countedLines(added) + " added"
	case added == 0:
		return "edited · " + countedLines(removed) + " removed"
	}
	return fmt.Sprintf("edited · %s added, %d removed", countedLines(added), removed)
}

func countedLines(n int) string {
	return fmt.Sprintf("%d %s", n, domain.Plural(n, "line", "lines"))
}

func (s *Sink) end(end domain.RunEnd) error {
	if end.Reason != domain.EndFinished {
		line := "zest: run ended: " + end.Reason.String()
		if end.Limit != domain.LimitNone {
			line += " (" + string(end.Limit) + ")"
		}
		if end.Message != "" && end.Message != end.Reason.String() {
			line += ": " + s.cfg.Sanitizer.Sanitize(end.Message)
		}
		if err := s.progress(line); err != nil {
			return err
		}
	}
	if line := domain.UnaskedLine(end.Unasked); line != "" {
		if err := s.progress("zest: " + line); err != nil {
			return err
		}
	}
	if line := end.CheckFiles.Line(); line != "" {
		if err := s.progress("zest: " + s.cfg.Sanitizer.Sanitize(line)); err != nil {
			return err
		}
	}
	if s.final == "" {
		return nil
	}
	answer, hidden := s.cfg.Sanitizer.ProseCounted(s.final)
	s.final = ""
	if hidden > 0 {
		if err := s.progress(fmt.Sprintf("zest: the answer had %d hidden %s, removed or shown escaped", hidden, domain.Plural(hidden, "character", "characters"))); err != nil {
			return err
		}
	}
	if !strings.HasSuffix(answer, "\n") {
		answer += "\n"
	}
	if _, err := io.WriteString(s.cfg.Stdout, answer); err != nil {
		err = fmt.Errorf("write the final answer to stdout: %w", err)
		return errors.Join(err, s.progress("zest: run ended: error: writing output: "+s.cfg.Sanitizer.Sanitize(err.Error())))
	}
	return nil
}

func (s *Sink) denied(ev domain.Event) string {
	line := "  denied (" + s.cfg.Sanitizer.Sanitize(string(ev.Decision.Source)) + ")"
	if ev.Decision.Detail != "" && ev.Decision.Source != permission.SourceHook && !s.blocked[ev.CallID] {
		line += ": " + s.cfg.Sanitizer.Sanitize(ev.Decision.Detail)
	}
	return line
}

func (s *Sink) kindAdvice(kind string) string {
	if kind == "" || s.cfg.ForModel || s.advised[kind] {
		return ""
	}
	s.advised[kind] = true
	return fmt.Sprintf("\n  to allow it: `zest permissions off %s`", s.cfg.Sanitizer.Reveal(s.cfg.Config)+kind)
}

func (s *Sink) result(o domain.Outcome) string {
	switch o.Status {
	case domain.StatusCompleted:
		line := "completed"
		switch {
		case o.HasExitCode:
			line = fmt.Sprintf("exit code %d", o.ExitCode)
		case o.Signal != "":
			line = "ended by signal " + s.cfg.Sanitizer.Sanitize(o.Signal)
		case o.IsError && o.Report != nil && o.Summary != "":
			return s.cfg.Sanitizer.Sanitize(o.Summary)
		case o.IsError:
			line = "the tool reported an error: " + s.firstLine(o.Content)
		}
		if o.Truncated {
			line += ", output truncated"
		}
		if o.Summary != "" {
			line += ": " + s.cfg.Sanitizer.Sanitize(o.Summary)
		}
		return line
	case domain.StatusRejected:
		return "rejected: " + s.firstLine(o.Reason())
	case domain.StatusFailed:
		return "failed: " + s.firstLine(o.Reason())
	case domain.StatusTimedOut:
		return o.TimedOut()
	case domain.StatusCancelled:
		return "cancelled"
	case domain.StatusNotRun:
		return "not run: " + s.cfg.Sanitizer.Sanitize(string(o.NotRun))
	}
	return fmt.Sprintf("unknown status %d", o.Status)
}

func (s *Sink) report(r *domain.HandoffReport) string {
	lines := []string{"  " + s.cfg.Sanitizer.Sanitize(r.Headline())}
	statuses := r.Statuses()
	for i, t := range r.Tasks {
		st := statuses[i]
		line := "[" + t.ID + "] missing"
		if st.ID != "" {
			line = "[" + t.ID + "] " + string(st.Status)
			if evidence, _, _ := strings.Cut(strings.TrimSpace(st.Evidence), "\n"); evidence != "" {
				line += ": " + evidence
			}
		}
		lines = append(lines, "    "+s.cfg.Sanitizer.Sanitize(line))
	}
	for _, fact := range r.Facts() {
		lines = append(lines, "    "+s.line(fact))
	}
	return strings.Join(lines, "\n")
}

func (s *Sink) firstLine(text string) string {
	line, _, _ := strings.Cut(s.cfg.Sanitizer.Sanitize(text), "\n")
	return line
}

func (s *Sink) web(ev domain.Event) string {
	line := "» " + domain.WebLine(ev.Web, s.exact)
	if outcome := domain.WebOutcome(ev.Web); outcome != "" {
		line += " · " + s.cfg.Sanitizer.Sanitize(outcome)
	}
	return line
}

func (s *Sink) exact(text string) string {
	return s.cfg.Sanitizer.Reveal(text)
}

func (s *Sink) line(text string) string {
	return s.cfg.Sanitizer.RevealLine(text)
}

func (s *Sink) progress(line string) error {
	if _, err := io.WriteString(s.cfg.Stderr, line+"\n"); err != nil {
		return fmt.Errorf("write progress to stderr: %w", err)
	}
	return nil
}
