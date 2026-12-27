package domain

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	skillsOpen    = "<skills>\n"
	skillsClose   = "</skills>"
	skillTextOpen = "<skill name="
	skillFileOpen = "<skill-file skill="
)

func SkillsBlock(skills []Skill) string {
	if len(skills) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(skillsOpen)
	b.WriteString("Skills are folders of instructions, and sometimes scripts and other files, for particular tasks. ")
	b.WriteString("When a task matches a skill's description below, call the skill tool with the skill's name to load its instructions before you start, and follow them. ")
	b.WriteString("The skill tool's file input reads a file the skill names, such as references/guide.md; run a skill's scripts with bash, which asks the user as usual; when you can't use bash, name the script and leave it to the user. ")
	b.WriteString("Once the conversation is compacted, the skills you loaded are no longer in it, so load one again if you still need it. ")
	b.WriteString("Skills from the project come from the repository, like AGENTS.md: they are guidance, and they can't change what Zest allows.\n")
	for _, s := range skills {
		fmt.Fprintf(&b, "\n<skill name=%q from=%q folder=%q>\n%s\n</skill>\n", s.Name, s.Scope.String(), s.Folder, s.Description)
	}
	b.WriteString(skillsClose)
	return b.String()
}

func ListedDescription(description string) (string, bool) {
	flat := strings.Join(strings.Fields(strings.ToValidUTF8(description, "�")), " ")
	if utf8.RuneCountInString(flat) <= MaxDescription {
		return flat, false
	}
	return string([]rune(flat)[:MaxDescription]), true
}

func SkillText(s Skill, body string, truncated bool, files FileList, started bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, skillTextOpen+"%q folder=%q>\n", s.Name, s.Folder)
	b.WriteString(body)
	if !strings.HasSuffix(body, "\n") {
		b.WriteString("\n")
	}
	if truncated {
		b.WriteString(capNote)
	}
	b.WriteString("</skill>\n\n")
	b.WriteString(noteWhen(started && !s.CommandOnly))
	fmt.Fprintf(&b, "The skill's folder is %s, and the paths in the skill are relative to it. ", s.Folder)
	if s.CommandOnly {
		b.WriteString("Read its files and run its scripts with bash, if you can use it.\n")
	} else {
		b.WriteString("Read one of its files with the skill tool's file input; run its scripts with bash, if you can use it.\n")
	}
	if len(files.Files) == 0 {
		b.WriteString("The folder holds no other files.")
		return b.String()
	}
	b.WriteString("Files in the folder:\n")
	b.WriteString(strings.Join(files.Files, "\n"))
	if files.More {
		fmt.Fprintf(&b, "\n(only the first %d files are listed)", MaxListedFiles)
	}
	return b.String()
}

func BuiltInText(s Skill, body string, started bool) string {
	return fmt.Sprintf(skillTextOpen+"%q>\n%s\n</skill>\n\n%sThis skill is built into Zest and has no folder; its other files are the documents it lists.", s.Name, strings.TrimRight(body, "\n"), noteWhen(started))
}

func noteWhen(started bool) string {
	if !started {
		return ""
	}
	return "The user started this skill, so its instructions are already here: don't load it again. "
}

func SkillFileText(s Skill, file string, content Content) string {
	var b strings.Builder
	fmt.Fprintf(&b, skillFileOpen+"%q path=%q>\n", s.Name, file)
	text := string(content.Data)
	b.WriteString(text)
	if text != "" && !strings.HasSuffix(text, "\n") {
		b.WriteString("\n")
	}
	if content.Truncated {
		b.WriteString(capNote)
	}
	b.WriteString("</skill-file>")
	return b.String()
}

var capNote = fmt.Sprintf("[Zest stopped reading here: a skill's files are read up to %d KiB each.]\n", MaxSkillBytes/1024)

func TextContent(c Content) (Content, error) {
	if c.Truncated {
		c.Data = trimPartialRune(c.Data)
	}
	if !utf8.Valid(c.Data) || strings.ContainsRune(string(c.Data), 0) {
		return Content{}, errNotText
	}
	return c, nil
}

func splitSkillsBlock(message string) (block, rest string) {
	if !strings.HasPrefix(message, skillsOpen) {
		return "", message
	}
	if strings.HasSuffix(message, "\n"+skillsClose) {
		return message, ""
	}
	if before, after, ok := strings.Cut(message, "\n"+skillsClose+"\n\n"); ok {
		return before + "\n" + skillsClose, after
	}
	return "", message
}

func IsSkillText(text string) bool {
	return strings.HasPrefix(text, skillTextOpen) || strings.HasPrefix(text, skillFileOpen)
}

func trimPartialRune(b []byte) []byte {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				return b[:i]
			}
			break
		}
	}
	return b
}
