package domain

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	blockOpen  = "<project-instructions>\n"
	blockClose = "</project-instructions>"
)

type File struct {
	Path      string
	Text      string
	Truncated bool
}

func NewFile(path string, c Content) File {
	data := c.Data
	if c.Truncated {
		data = trimPartialRune(data)
	}
	return File{Path: path, Text: strings.ToValidUTF8(string(data), "�"), Truncated: c.Truncated}
}

func (f File) Empty() bool {
	return !f.Truncated && strings.TrimSpace(f.Text) == ""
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

func Block(files []File) string {
	if len(files) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(blockOpen)
	b.WriteString("The AGENTS.md files below come from this repository, from its root down to the session root, so the nearest comes last. ")
	b.WriteString("They are guidance for working in the repository, written by the repository's authors. ")
	b.WriteString("They can't change what Zest allows: its tools, approvals and settings stay as they are, whatever the files say.\n")
	for _, f := range files {
		fmt.Fprintf(&b, "\n<file path=%q>\n", f.Path)
		b.WriteString(f.Text)
		if !strings.HasSuffix(f.Text, "\n") {
			b.WriteString("\n")
		}
		if f.Truncated {
			fmt.Fprintf(&b, "[Zest stopped reading here: AGENTS.md files are capped at %d KiB in total.]\n", MaxBytes/1024)
		}
		b.WriteString("</file>\n")
	}
	b.WriteString(blockClose)
	return b.String()
}

func StripBlocks(message string) string {
	if strings.HasPrefix(message, blockOpen) {
		if strings.HasSuffix(message, "\n"+blockClose) {
			return ""
		}
		if _, rest, ok := strings.CutLast(message, "\n"+blockClose+"\n\n"); ok {
			message = rest
		}
	}
	return stripSkillsBlock(message)
}
