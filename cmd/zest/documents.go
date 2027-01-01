package main

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"

	"github.com/bezmoradi/zest/docs"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/services"
)

const documentsIndex = "README.md"

var (
	indexLine    = regexp.MustCompile(`(?m)^- \[[^\]]+\]\(([^)]+)\): (.+)$`)
	relativeLink = regexp.MustCompile(`\]\(([^):#\s][^):#\s]*)(#[^)\s]*)?\)`)
)

func guideDocuments() ([]instructions.Document, error) {
	index, err := docs.Files.ReadFile(documentsIndex)
	if err != nil {
		return nil, fmt.Errorf("reading the list of documents: %w", err)
	}
	about := map[string]string{}
	for _, line := range indexLine.FindAllStringSubmatch(string(index), -1) {
		about[line[1]] = line[2]
	}
	var documents []instructions.Document
	inGuide := map[string]bool{}
	err = fs.WalkDir(docs.Files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || name == documentsIndex {
			return err
		}
		text, err := docs.Files.ReadFile(name)
		if err != nil {
			return err
		}
		if about[name] == "" {
			return fmt.Errorf("docs/%s has no line for docs/%s", documentsIndex, name)
		}
		documents = append(documents, instructions.Document{Path: name, About: about[name], Text: string(text)})
		inGuide[name] = true
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reading the documents: %w", err)
	}
	for i, d := range documents {
		documents[i].Text = withWebLinks(d, inGuide)
	}
	return append(documents, shellHelp()), nil
}

func withWebLinks(d instructions.Document, inGuide map[string]bool) string {
	return relativeLink.ReplaceAllStringFunc(d.Text, func(link string) string {
		parts := relativeLink.FindStringSubmatch(link)
		target := path.Join(path.Dir(d.Path), parts[1])
		if inGuide[target] {
			return link
		}
		return "](" + sourceAddress() + path.Join("docs", target) + parts[2] + ")"
	})
}

func writeGuideDocuments(b *strings.Builder) error {
	documents, err := guideDocuments()
	if err != nil {
		return err
	}
	for _, d := range documents {
		fmt.Fprintf(b, "- `%s`: %s\n", d.Path, d.About)
	}
	return nil
}
