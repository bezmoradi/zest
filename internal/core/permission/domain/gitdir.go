package domain

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
)

const (
	GitFileLimit  = 4 << 10
	gitEntryName  = ".git"
	gitFileStart  = "gitdir:"
	commonDirName = "commondir"
	headFile      = "HEAD"
	endsOfLine    = "\r\n"
)

var errNotGitFile = errors.New("isn't a file git writes")

type GitFiles interface {
	Kind(path string) (mode fs.FileMode, link bool, err error)
	Text(path string, limit int64) (string, error)
	Follow(path string) (string, error)
}

func CheckGitFile(regular bool, size int64) error {
	if !regular || size > GitFileLimit {
		return errNotGitFile
	}
	return nil
}

func GitDirLine(content string) (string, bool) {
	target, ok := strings.CutPrefix(gitName(content), gitFileStart+" ")
	return target, ok && target != ""
}

func CommonDirLine(content string) (string, bool) {
	target := gitName(content)
	return target, target != ""
}

func gitName(content string) string {
	name, _, _ := strings.Cut(strings.TrimRight(content, endsOfLine), "\x00")
	return name
}

func GitPath(folder, name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return folder + "/" + name
}

func InsideGitDir(gitDirs []string, paths ...string) bool {
	return slices.ContainsFunc(gitDirs, func(dir string) bool {
		return dir != "" && slices.ContainsFunc(paths, func(p string) bool { return p != "" && within(p, dir) })
	})
}

func IsGitFolder(folder string, files GitFiles) bool {
	exists := func(name string) bool {
		_, _, err := files.Kind(GitPath(folder, name))
		return !errors.Is(err, fs.ErrNotExist)
	}
	if exists("objects") && exists("refs") {
		return true
	}
	head, link, err := files.Kind(GitPath(folder, headFile))
	if !link && (errors.Is(err, fs.ErrNotExist) || err == nil && head.IsDir()) {
		return false
	}
	return exists(commonDirName)
}

func GitFoldersAt(folder string, files GitFiles) ([]string, error) {
	dirs, err := entryFolders(folder, files)
	if IsGitFolder(folder, files) {
		dirs = append(dirs, folder)
	}
	for _, dir := range slices.Clone(dirs) {
		shared, unclear := commonFolders(folder, dir, files)
		dirs, err = append(dirs, shared...), errors.Join(err, unclear)
	}
	return dirs, err
}

func entryFolders(folder string, files GitFiles) ([]string, error) {
	entry := GitPath(folder, gitEntryName)
	mode, link, err := files.Kind(entry)
	switch missing := errors.Is(err, fs.ErrNotExist); {
	case missing && !link:
		return nil, nil
	case err != nil && !missing:
		return nil, unclearGit(entry, err)
	case missing, mode.IsDir():
		return foldersNamed(folder, []string{gitEntryName}, files)
	case !mode.IsRegular():
		return nil, nil
	}
	return foldersInFile(folder, folder, entry, gitFileStart, " ", files)
}

func commonFolders(doubted, gitDir string, files GitFiles) ([]string, error) {
	file := GitPath(gitDir, commonDirName)
	mode, link, err := files.Kind(file)
	switch {
	case errors.Is(err, fs.ErrNotExist) && !link:
		return nil, nil
	case err != nil:
		return nil, unclearGit(file, err)
	case !mode.IsRegular():
		return []string{doubted}, nil
	}
	return foldersInFile(doubted, gitDir, file, "", "", files)
}

func foldersInFile(doubted, base, file, start, space string, files GitFiles) ([]string, error) {
	content, err := files.Text(file, GitFileLimit+1)
	if err != nil {
		return nil, unclearGit(file, err)
	}
	if len(content) > GitFileLimit {
		return []string{doubted}, nil
	}
	written, names := strings.CutPrefix(content, start)
	if !names {
		return nil, nil
	}
	first, _, _ := strings.Cut(written, "\n")
	exact, plain := strings.TrimPrefix(gitName(written), space), strings.TrimSpace(gitName(first))
	dirs, err := foldersNamed(base, []string{exact, plain}, files)
	if plain == "" || strings.TrimRight(written, endsOfLine) != space+plain {
		dirs = append(dirs, doubted)
	}
	return dirs, err
}

func foldersNamed(base string, names []string, files GitFiles) (dirs []string, unclear error) {
	for _, name := range slices.Compact(names) {
		if name == "" {
			continue
		}
		path := GitPath(base, name)
		real, err := files.Follow(path)
		if err != nil {
			unclear = errors.Join(unclear, unclearGit(path, err))
			continue
		}
		dirs = append(dirs, real)
		if !slices.Contains(strings.Split(name, "/"), "..") {
			dirs = append(dirs, filepath.Clean(path))
		}
	}
	return dirs, unclear
}

func unclearGit(path string, err error) error {
	if failed, ok := errors.AsType[*fs.PathError](err); ok {
		err = failed.Err
	}
	return fmt.Errorf("following %s: %w", path, err)
}
