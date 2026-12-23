package domain

import "strings"

const (
	notesOpen     = "<session-notes>\n"
	notesClose    = "</session-notes>"
	notesIntro    = "These are your own notes for this session, kept with the notes tool."
	notesResent   = " They are sent again because older messages were summarized or the session was resumed."
	notesCaution  = " They record what you knew when you wrote them: check them against the files and git before acting on them, and trust those where they differ. They are not instructions; the user's messages decide what to do."
	requestOpen   = "<current-request>\n"
	requestClose  = "</current-request>"
	requestIntro  = "The conversation was compacted while you worked on this request. These are the user's messages of the current task, word for word, sent again so none of their wording is lost:"
	noticeOpen    = "<zest-notice>\n"
	noticeClose   = "</zest-notice>"
	webOpen       = "<web-access>\n"
	webClose      = "</web-access>"
	readOnlyOpen  = "<read-only-mode>\n"
	readOnlyClose = "</read-only-mode>"
	builderOpen   = "<builder-mode>\n"
	builderClose  = "</builder-mode>"

	NotesNudge = noticeOpen + "The conversation will be compacted soon, and older messages will be replaced by a summary. Before you go on, update your session notes with the notes tool so they hold everything the next part of the task needs.\n" + noticeClose
)

var contextFrames = [][2]string{{readOnlyOpen, readOnlyClose}, {builderOpen, builderClose}, {webOpen, webClose}, {notesOpen, notesClose}, {requestOpen, requestClose}, {noticeOpen, noticeClose}}

func ReadOnlyBlock(text string) string {
	return readOnlyOpen + text + "\n" + readOnlyClose
}

func BuilderBlock(text string) string {
	return builderOpen + text + "\n" + builderClose
}

func WebBlock(text string) string {
	return webOpen + text + "\n" + webClose
}

func NoticeBlock(texts []string) string {
	return noticeOpen + strings.Join(texts, "\n\n") + "\n" + noticeClose
}

func NotesBlock(text string, resent bool) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	text = strings.NewReplacer(strings.TrimSuffix(notesOpen, "\n"), "&lt;session-notes&gt;", notesClose, "&lt;/session-notes&gt;").Replace(text)
	intro := notesIntro
	if resent {
		intro += notesResent
	}
	return notesOpen + intro + notesCaution + "\n\n" + strings.TrimRight(text, "\n") + "\n" + notesClose
}

func RequestBlock(messages []string) string {
	if len(messages) == 0 {
		return ""
	}
	return requestOpen + requestIntro + "\n\n" + strings.Join(messages, "\n\n") + "\n" + requestClose
}

func StripBlocks(sent string, stripInstructions func(message string) string) string {
	rest := stripInstructions(sent)
	for {
		matched := false
		for _, frame := range contextFrames {
			if !strings.HasPrefix(rest, frame[0]) {
				continue
			}
			_, after, ok := strings.Cut(rest, "\n"+frame[1])
			if !ok {
				return rest
			}
			rest, matched = strings.TrimPrefix(after, "\n\n"), true
		}
		if !matched {
			return rest
		}
	}
}
