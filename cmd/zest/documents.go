package main

import (
	"fmt"
	"io/fs"
	"regexp"
	"strings"

	"github.com/bezmoradi/zest/docs"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/services"
)

const documentsIndex = "README.md"

var indexLine = regexp.MustCompile(`(?m)^- \[[^\]]+\]\(([^)]+)\): (.+)$`)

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
	err = fs.WalkDir(docs.Files, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || path == documentsIndex {
			return err
		}
		text, err := docs.Files.ReadFile(path)
		if err != nil {
			return err
		}
		if about[path] == "" {
			return fmt.Errorf("docs/%s has no line for docs/%s", documentsIndex, path)
		}
		documents = append(documents, instructions.Document{Path: path, About: about[path], Text: string(text)})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reading the documents: %w", err)
	}
	return documents, nil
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
