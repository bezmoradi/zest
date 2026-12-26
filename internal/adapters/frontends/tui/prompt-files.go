package tui

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

const (
	promptFileSuffix     = ".md"
	promptFileEnd        = "\n"
	promptFileMode       = 0o600
	promptFolderMode     = 0o700
	promptTempPattern    = ".prompt-*.tmp"
	promptNameMax        = 64
	promptNameShape      = "1 to 64 letters, digits, spaces, - and _, with no space at either end"
	promptFileNameRule   = "its file name isn't a prompt's name, which is " + promptNameShape
	promptNotUTF8        = "it isn't UTF-8 text"
	promptEmpty          = "it is empty"
	suggestedNameWords   = 5
	suggestedNameMax     = 40
	suggestedNameDefault = "prompt"
	byteOrderMark        = "\ufeff"
)

type savedPrompt struct {
	name    string
	file    string
	text    string
	problem string
	folder  bool
}

type promptFolder struct {
	path       string
	plainWrite func(error) error
}

func (f promptFolder) list() ([]savedPrompt, error) {
	entries, err := os.ReadDir(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("can't read %s: %w", f.path, plainRead(err))
	}
	var prompts []savedPrompt
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), promptFileSuffix)
		if !ok || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		prompts = append(prompts, f.read(name, e))
	}
	slices.SortStableFunc(prompts, func(a, b savedPrompt) int { return byName(a.name, b.name) })
	return prompts, nil
}

func (f promptFolder) read(name string, e fs.DirEntry) savedPrompt {
	p := savedPrompt{name: name, file: filepath.Join(f.path, e.Name()), folder: e.IsDir()}
	if !validPromptName(name) {
		p.problem = promptFileNameRule
		return p
	}
	if p.folder {
		p.problem = "it is a folder" + onlyRegularFiles
		return p
	}
	data, err := readFolderFile(p.file)
	if err != nil {
		p.problem = plainRead(err).Error()
		return p
	}
	text := strings.TrimPrefix(unixLineEndings(string(data)), byteOrderMark)
	p.text = strings.TrimRightFunc(text, unicode.IsSpace)
	p.problem = promptTextProblem(p.text)
	return p
}

func promptTextProblem(text string) string {
	switch {
	case len(text) > maxFolderFileBytes:
		return folderFileTooLarge
	case !utf8.ValidString(text):
		return promptNotUTF8
	case strings.TrimSpace(text) == "":
		return promptEmpty
	}
	return ""
}

func plainRead(err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return errors.New("your account has no permission to read it")
	}
	if perr, ok := errors.AsType[*fs.PathError](err); ok {
		return perr.Err
	}
	return err
}

func validPromptName(name string) bool {
	return name != "" && strings.TrimSpace(name) == name && utf8.RuneCountInString(name) <= promptNameMax && !strings.ContainsFunc(name, func(r rune) bool { return !promptNameRune(r) })
}

func promptNameRune(r rune) bool {
	return r == ' ' || r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r)
}

func suggestedPromptName(text string, taken []savedPrompt) string {
	words := strings.FieldsFunc(text, func(r rune) bool { return r == ' ' || !promptNameRune(r) })
	name := ""
	for _, word := range words[:min(len(words), suggestedNameWords)] {
		longer := strings.TrimSpace(name + " " + word)
		if utf8.RuneCountInString(longer) > suggestedNameMax {
			break
		}
		name = longer
	}
	if name == "" {
		name = suggestedNameDefault
	}
	free := name
	for n := 2; hasPromptName(taken, free); n++ {
		free = fmt.Sprintf("%s %d", name, n)
	}
	return free
}

func (f promptFolder) changed(p savedPrompt) (now savedPrompt, changed bool, err error) {
	prompts, err := f.list()
	if err != nil {
		return p, false, err
	}
	at := slices.IndexFunc(prompts, func(other savedPrompt) bool { return other.file == p.file })
	if at < 0 {
		return p, false, nil
	}
	return prompts[at], prompts[at] != p, nil
}

func hasPromptName(prompts []savedPrompt, name string) bool {
	_, ok := promptNamed(prompts, name)
	return ok
}

func promptNamed(prompts []savedPrompt, name string) (savedPrompt, bool) {
	at := slices.IndexFunc(prompts, func(p savedPrompt) bool { return p.name == name })
	if at < 0 {
		at = slices.IndexFunc(prompts, func(p savedPrompt) bool { return strings.EqualFold(p.name, name) })
	}
	if at < 0 {
		return savedPrompt{}, false
	}
	return prompts[at], true
}

func (f promptFolder) create(name, text string) error {
	if err := os.MkdirAll(f.path, promptFolderMode); err != nil {
		return &folderError{path: f.path, err: f.plainWrite(err)}
	}
	return f.write(filepath.Join(f.path, name+promptFileSuffix), text, os.Link)
}

func (f promptFolder) replace(file, text string) error {
	return f.write(file, text, os.Rename)
}

func (f promptFolder) write(file, text string, place func(from, to string) error) (err error) {
	unlock, err := f.lockForWriting()
	if err != nil {
		return f.cantWrite(file, err)
	}
	defer func() { err = errors.Join(err, unlock()) }()
	tmp, err := os.CreateTemp(f.path, promptTempPattern)
	if err != nil {
		return f.cantWrite(file, err)
	}
	defer func() {
		if rerr := os.Remove(tmp.Name()); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("removing the temporary file: %w", rerr))
		}
	}()
	_, werr := tmp.WriteString(text + promptFileEnd)
	if err := errors.Join(werr, tmp.Chmod(promptFileMode), tmp.Sync(), tmp.Close()); err != nil {
		return f.cantWrite(file, err)
	}
	if err := place(tmp.Name(), file); err != nil {
		return f.cantWrite(file, err)
	}
	return nil
}

func (f promptFolder) lockForWriting() (unlock func() error, err error) {
	folder, err := os.Open(f.path)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, folder.Close())
		}
	}()
	err = flock(folder, syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		err = f.removeLeftovers()
	} else if errors.Is(err, syscall.EWOULDBLOCK) {
		err = nil
	}
	if err != nil {
		return nil, err
	}
	if err := flock(folder, syscall.LOCK_SH); err != nil {
		return nil, err
	}
	return folder.Close, nil
}

func flock(file *os.File, how int) error {
	for {
		if err := syscall.Flock(int(file.Fd()), how); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

func (f promptFolder) removeLeftovers() error {
	entries, err := os.ReadDir(f.path)
	if err != nil {
		return err
	}
	for _, e := range entries {
		leftover, err := filepath.Match(promptTempPattern, e.Name())
		if err != nil {
			return err
		}
		if !leftover || e.IsDir() {
			continue
		}
		if err := os.Remove(filepath.Join(f.path, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (f promptFolder) cantWrite(file string, err error) error {
	return fmt.Errorf("can't write %s: %w", file, f.plainWrite(err))
}

func (f promptFolder) remove(file string) error {
	if err := os.Remove(file); err != nil {
		return fmt.Errorf("can't delete %s: %w", file, f.plainWrite(err))
	}
	return nil
}
