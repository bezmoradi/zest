package services

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/bezmoradi/zest/internal/core/instructions/domain"
	"github.com/bezmoradi/zest/internal/core/instructions/ports"
)

const LongestSkillName = domain.MaxSkillName

type Skills struct {
	List          []domain.Skill
	Notices       []string
	UserFolder    string
	ProjectFolder string
	rules         ports.FileRules
	builtIn       BuiltIn
}

type BuiltIn struct {
	Name        string
	Description string
	Text        func() (string, error)
	Documents   func() ([]Document, error)
}

func (s Skills) Block() string {
	return domain.SkillsBlock(slices.DeleteFunc(s.ForModel(), builtInSkill))
}

func (s Skills) BuiltIn() (domain.Skill, bool) {
	i := slices.IndexFunc(s.List, builtInSkill)
	if i < 0 {
		return domain.Skill{}, false
	}
	return s.List[i], true
}

func builtInSkill(skill domain.Skill) bool {
	return skill.Scope == domain.ScopeBuiltIn
}

func (s Skills) With(b BuiltIn) Skills {
	mine := domain.Skill{Name: b.Name, Description: b.Description, Scope: domain.ScopeBuiltIn}
	at, taken := slices.BinarySearchFunc(s.List, mine, func(a, b domain.Skill) int { return cmp.Compare(a.Name, b.Name) })
	s.List = slices.Clone(s.List)
	switch {
	case taken && s.List[at].Scope == domain.ScopeUser:
		return s
	case taken:
		s.note("%s: Zest has a built-in skill of this name, so it ignores the project's in %s; one of your own would replace the built-in one", b.Name, s.List[at].Found)
		mine.Shadows = true
		s.List[at] = mine
	default:
		s.List = slices.Insert(s.List, at, mine)
	}
	s.builtIn = b
	return s
}

func (s Skills) ForModel() []domain.Skill {
	return slices.DeleteFunc(slices.Clone(s.List), func(skill domain.Skill) bool { return skill.CommandOnly })
}

func (s Skills) Names() []string {
	listed := s.ForModel()
	names := make([]string, 0, len(listed))
	for _, skill := range listed {
		names = append(names, skill.Name)
	}
	return names
}

func FindSkills(ctx context.Context, src ports.SkillSource, rules ports.FileRules, home, project string) Skills {
	out := Skills{rules: rules}
	var user, proj []domain.Skill
	if home != "" {
		out.UserFolder = domain.SkillsFolder(home)
		user = out.scan(ctx, src, domain.ScopeUser, out.UserFolder, "")
	}
	out.ProjectFolder = domain.SkillsFolder(project)
	if onePlace(src, home, project, domain.SkillsFolder) {
		out.ProjectFolder = out.UserFolder
	} else {
		proj = out.scan(ctx, src, domain.ScopeProject, out.ProjectFolder, project)
	}
	list, shadowing, notices := merge(skillKind, user, proj)
	for i := range list {
		list[i].Shadows = shadowing[list[i].Name]
	}
	out.List, out.Notices = list, append(out.Notices, notices...)
	return out
}

func (s *Skills) scan(ctx context.Context, src ports.SkillSource, scope domain.SkillScope, dir, confineTo string) []domain.Skill {
	found, err := src.Scan(ctx, dir, confineTo)
	if err != nil {
		s.note("couldn't look for skills in %s: %v", dir, err)
		return nil
	}
	for _, skipped := range found.Skipped {
		s.note("skipped %s: %v", skipped.Path, skipped.Err)
	}
	if found.Stopped {
		s.note("stopped looking for skills in %s after %d folders or %d skills; any further skills there weren't found", dir, domain.MaxScanFolders, domain.MaxSkills)
	}
	var skills []domain.Skill
	for _, f := range found.Folders {
		if skill, ok := s.read(ctx, src, scope, f); ok {
			skills = append(skills, skill)
		}
	}
	first, notices := firstOfEach(skillKind, dir, skills)
	s.Notices = append(s.Notices, notices...)
	return first
}

func (s *Skills) read(ctx context.Context, src ports.SkillSource, scope domain.SkillScope, f domain.SkillFolder) (domain.Skill, bool) {
	folder := filepath.Base(f.Found)
	c, err := s.readText(ctx, src, domain.Skill{Scope: scope, Folder: f.Real, Found: f.Found}, domain.SkillFileName)
	if err != nil {
		s.note("%s: skipped the skill in %s: its %s: %v", folder, f.Found, domain.SkillFileName, err)
		return domain.Skill{}, false
	}
	fm, _, err := domain.ParseFrontmatter(string(c.Data))
	switch {
	case err != nil:
		s.note("%s: skipped the skill in %s: %v", folder, f.Found, err)
		return domain.Skill{}, false
	case fm.Name == "":
		s.note("%s: skipped the skill in %s: its %s has no name", folder, f.Found, domain.SkillFileName)
		return domain.Skill{}, false
	}
	description, cut := domain.ListedDescription(fm.Description)
	if description == "" {
		s.note("%s: skipped the skill in %s: its %s has no description", fm.Name, f.Found, domain.SkillFileName)
		return domain.Skill{}, false
	}
	if problem := domain.NameProblem(fm.Name); problem != "" {
		s.note("%s: the skill in %s: %s, so it can't be started as a command; loaded anyway", fm.Name, f.Found, problem)
	}
	if fm.Name != folder {
		s.note("%s: the skill in %s isn't named %s like its folder; loaded anyway", fm.Name, f.Found, folder)
	}
	if c.Truncated {
		s.note("%s: the skill in %s has a %s over %d KiB, so the model gets only its first %d KiB", fm.Name, f.Found, domain.SkillFileName, domain.MaxSkillBytes>>10, domain.MaxSkillBytes>>10)
	}
	if cut {
		s.note("%s: the skill in %s has a description longer than %d characters, so the list gives only the first %d", fm.Name, f.Found, domain.MaxDescription, domain.MaxDescription)
	}
	commandOnly, err := domain.CommandOnly(fm.DisableModelInvocation)
	if err != nil {
		s.note("%s: the skill in %s: %v", fm.Name, f.Found, err)
	}
	return domain.Skill{Name: fm.Name, Description: description, Scope: scope, Folder: f.Real, Found: f.Found, CommandOnly: commandOnly}, true
}

func (s *Skills) note(format string, args ...any) {
	s.Notices = append(s.Notices, Notice(format, args...))
}

func (s Skills) find(name string) (domain.Skill, error) {
	i := slices.IndexFunc(s.List, func(skill domain.Skill) bool { return skill.Name == name })
	if i < 0 {
		return domain.Skill{}, fmt.Errorf("no skill named %q is installed", name)
	}
	return s.List[i], nil
}

func (s Skills) Load(ctx context.Context, src ports.SkillSource, name, file string) (string, error) {
	skill, err := s.find(name)
	if err != nil {
		return "", err
	}
	if skill.CommandOnly {
		return "", fmt.Errorf("only the user can start the skill %s, as /%s", name, name)
	}
	if file != "" && builtInSkill(skill) {
		documents, err := s.builtIn.Documents()
		if err != nil {
			return "", err
		}
		text, err := readDocument(documents, file)
		if err != nil {
			return "", err
		}
		return domain.SkillFileText(skill, file, domain.Content{Data: []byte(text)}), nil
	}
	if file == "" {
		return s.instructionsText(ctx, src, skill, false, func(body string) string { return body })
	}
	rel, err := domain.SkillFile(file)
	if err != nil {
		return "", fmt.Errorf("refused %s: %w", file, err)
	}
	c, err := s.readText(ctx, src, skill, rel)
	switch {
	case errors.Is(err, domain.ErrOutsideSkill), errors.Is(err, domain.ErrSecretName), errors.Is(err, domain.ErrZestFolder):
		return "", fmt.Errorf("refused %s: %w", rel, err)
	case err != nil:
		return "", fmt.Errorf("couldn't read %s: %w", rel, err)
	}
	return domain.SkillFileText(skill, rel, c), nil
}

func (s Skills) readText(ctx context.Context, src ports.SkillSource, skill domain.Skill, file string) (domain.Content, error) {
	c, err := src.Read(ctx, skill.Folder, file, domain.MaxSkillBytes)
	if err != nil {
		return domain.Content{}, err
	}
	local := filepath.FromSlash(file)
	return checkedText(s.rules, skill.Scope, c, filepath.Join(skill.Found, local), filepath.Join(skill.Folder, local))
}

func (s Skills) Command(ctx context.Context, src ports.SkillSource, name, arguments string) (string, error) {
	skill, err := s.find(name)
	if err != nil {
		return "", err
	}
	fill := domain.CommandBody
	if builtInSkill(skill) {
		fill = domain.WithArguments
	}
	return s.instructionsText(ctx, src, skill, true, func(body string) string { return fill(body, arguments) })
}

func (s Skills) instructionsText(ctx context.Context, src ports.SkillSource, skill domain.Skill, started bool, edit func(body string) string) (string, error) {
	if builtInSkill(skill) {
		text, err := s.builtIn.Text()
		if err != nil {
			return "", fmt.Errorf("couldn't write the guide: %w", err)
		}
		return domain.BuiltInText(skill, edit(text), started), nil
	}
	c, err := s.readText(ctx, src, skill, domain.SkillFileName)
	if err != nil {
		return "", fmt.Errorf("couldn't read %s: %w", domain.SkillFileName, err)
	}
	_, body, err := domain.ParseFrontmatter(string(c.Data))
	if err != nil {
		return "", fmt.Errorf("couldn't read %s: %w", domain.SkillFileName, err)
	}
	files, err := src.Files(ctx, skill.Folder)
	if err != nil {
		return "", fmt.Errorf("couldn't list the skill's files: %w", err)
	}
	return domain.SkillText(skill, edit(body), c.Truncated, files, started), nil
}
