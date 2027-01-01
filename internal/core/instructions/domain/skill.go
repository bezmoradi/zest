package domain

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	SkillFileName    = "SKILL.md"
	MaxSkillBytes    = 64 * 1024
	MaxSkillName     = 64
	MaxDescription   = 1024
	MaxSkills        = 100
	MaxScanFolders   = 2000
	MaxScanDepth     = 4
	MaxListedFiles   = 50
	skillsFolderName = "skills"
	agentsFolderName = ".agents"

	disableModelInvocation = "disable-model-invocation"
	argumentsPlaceholder   = "$ARGUMENTS"
)

var (
	ErrOutsideSkill   = errors.New("it leads outside the skill's folder")
	ErrOutsideProject = errors.New("it is a symbolic link that leads outside the project")
	errNotText        = errors.New("it isn't UTF-8 text")
	errNoPermission   = errors.New("you don't have permission to read it")
	ErrDangling       = errors.New("it is a symbolic link to something that doesn't exist")
	ErrProjectRoot    = errors.New("it is a symbolic link to the project root, which would make every file in the project part of the skill")
	errAbsoluteFile   = errors.New("give a path relative to the skill's folder, such as references/guide.md")
	errSkillItself    = errors.New("it names the skill's folder itself; leave file out to load the skill")
)

type SkillScope int

const (
	ScopeUser SkillScope = iota + 1
	ScopeProject
	ScopeBuiltIn
)

func (s SkillScope) String() string {
	switch s {
	case ScopeUser:
		return "user"
	case ScopeProject:
		return "project"
	case ScopeBuiltIn:
		return "built in"
	}
	return "unknown"
}

func PlainReadError(err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return errNoPermission
	}
	return err
}

type Listing struct {
	Name  string
	Scope SkillScope
	Found string
}

type Skill struct {
	Name        string
	Description string
	Scope       SkillScope
	Folder      string
	Found       string
	CommandOnly bool
	Shadows     bool
}

func (s Skill) Typable() bool {
	return NameProblem(s.Name) == ""
}

type SkillFolder struct {
	Found string
	Real  string
}

type SkippedFolder struct {
	Path string
	Err  error
}

type SkillScan struct {
	Folders []SkillFolder
	Skipped []SkippedFolder
	Stopped bool
}

type FileList struct {
	Files []string
	More  bool
}

func SkillsFolder(base string) string {
	return filepath.Join(base, agentsFolderName, skillsFolderName)
}

func (s Skill) Listing() Listing {
	return Listing{Name: s.Name, Scope: s.Scope, Found: s.Found}
}

func NameProblem(name string) string {
	if utf8.RuneCountInString(name) > MaxSkillName {
		return fmt.Sprintf("its name is longer than %d characters", MaxSkillName)
	}
	if strings.HasPrefix(name, "-") || strings.HasSuffix(name, "-") || strings.Contains(name, "--") {
		return "its name starts or ends with a hyphen, or has two in a row"
	}
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return "its name has characters other than lowercase letters, digits and hyphens"
		}
	}
	return ""
}

func SkillFile(file string) (string, error) {
	switch {
	case file == "":
		return "", errors.New("file is empty")
	case strings.ContainsRune(file, 0):
		return "", errors.New("file contains a NUL character")
	case filepath.IsAbs(file):
		return "", errAbsoluteFile
	}
	clean := path.Clean(filepath.ToSlash(file))
	switch {
	case clean == ".":
		return "", errSkillItself
	case clean == ".." || strings.HasPrefix(clean, "../"):
		return "", ErrOutsideSkill
	}
	return clean, nil
}

func Inside(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func CommandOnly(value string) (bool, error) {
	switch value {
	case "", "false", "False", "FALSE":
		return false, nil
	case "true", "True", "TRUE":
		return true, nil
	}
	return true, fmt.Errorf("%s is %q, not true or false, so Zest takes it as true: only you can start the skill", disableModelInvocation, value)
}

func CommandBody(body, arguments string) string {
	if strings.Contains(body, argumentsPlaceholder) {
		return strings.ReplaceAll(body, argumentsPlaceholder, arguments)
	}
	return WithArguments(body, arguments)
}

func WithArguments(body, arguments string) string {
	if arguments == "" {
		return body
	}
	return strings.TrimRight(body, "\n") + "\n\nARGUMENTS: " + arguments
}
