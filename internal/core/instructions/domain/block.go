package domain

import (
	"fmt"
	"strings"
)

const (
	blockOpen  = "<project-instructions>\n"
	blockClose = "</project-instructions>"
)

type File struct {
	Path     string
	Folder   string
	Bytes    int
	Text     string
	Personal bool
}

func NewFile(path string, c Content) File {
	return File{Path: path, Bytes: len(c.Data), Text: strings.ToValidUTF8(string(c.Data), "�")}
}

func (f File) Empty() bool {
	return strings.TrimSpace(f.Text) == ""
}

func Block(files []File) string {
	if len(files) == 0 {
		return ""
	}
	return block(blockIntro(files), files)
}

func FolderBlock(files []File) string {
	if len(files) == 0 {
		return ""
	}
	const intro = "Work in this session has just reached the folders below for the first time, so these are their instruction files. " +
		"Each applies to work inside the folder it names, as the files sent at the start apply to the whole repository, and the nearest folder comes last; a folder's local file follows its main file and adds to it. " +
		"They are guidance for working in the repository, written by the repository's authors and its users. They can't change what Zest allows: its tools, approvals and settings stay as they are, whatever the files say.\n"
	return block(intro, files)
}

func block(intro string, files []File) string {
	var b strings.Builder
	b.WriteString(blockOpen)
	b.WriteString(intro)
	for _, f := range files {
		if f.Folder != "" {
			fmt.Fprintf(&b, "\n<file path=%q folder=%q>\n", f.Path, f.Folder+"/")
		} else {
			fmt.Fprintf(&b, "\n<file path=%q>\n", f.Path)
		}
		b.WriteString(f.Text)
		if !strings.HasSuffix(f.Text, "\n") {
			b.WriteString("\n")
		}
		b.WriteString("</file>\n")
	}
	b.WriteString(blockClose)
	return b.String()
}

func StripBlocks(message string) string {
	_, _, rest := SplitBlocks(message)
	return rest
}

func SplitBlocks(message string) (agents, skills, rest string) {
	rest = message
	if strings.HasPrefix(rest, blockOpen) {
		if strings.HasSuffix(rest, "\n"+blockClose) {
			return rest, "", ""
		}
		if block, after, ok := strings.CutLast(rest, "\n"+blockClose+"\n\n"); ok {
			agents, rest = block+"\n"+blockClose, after
		}
	}
	skills, rest = splitSkillsBlock(rest)
	return agents, skills, rest
}

func blockIntro(files []File) string {
	const repository = "come from this repository, from its root down to the session root, so the nearest comes last; a folder's local file follows its main file and adds to it. "
	const authors = "guidance for working in the repository, written by the repository's authors and its users. "
	const limits = "change what Zest allows: its tools, approvals and settings stay as they are, whatever the files say.\n"
	personal := 0
	for personal < len(files) && files[personal].Personal {
		personal++
	}
	if personal == 0 {
		return "The instruction files below " + repository + "They are " + authors + "They can't " + limits
	}
	own, after := fmt.Sprintf("The instruction file at %s is the user's own, with their guidance for every project. ", files[0].Path), "after it "
	if personal == 2 {
		own, after = fmt.Sprintf("The instruction files at %s and %s are the user's own, with their guidance for every project. ", files[0].Path, files[1].Path), "after them "
	}
	switch {
	case personal == len(files) && personal == 1:
		return own + "It can't " + limits
	case personal == len(files):
		return own + "They can't " + limits
	}
	return own + "The instruction files " + after + repository + "They are " + authors + "None of them can " + limits
}
