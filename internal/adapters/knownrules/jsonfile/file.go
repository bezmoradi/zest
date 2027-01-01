package jsonfile

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/bezmoradi/zest/internal/adapters/privatefile"
	"github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
	"github.com/bezmoradi/zest/internal/core/permission/ports"
)

const (
	fileName  = "known-rules.json"
	fileLabel = "the file of the permission rules Zest last saw"
)

type File struct {
	file *privatefile.File
}

var _ ports.KnownRules = (*File)(nil)

func New(dir string) *File {
	return &File{file: privatefile.New(filepath.Join(dir, fileName), fileLabel, privatefile.Limit{Bytes: 16 << 20, Words: "16 MiB"})}
}

type savedRules struct {
	Kinds          []string     `json:"autopilot_asks"`
	Allow          []savedEntry `json:"allow,omitempty"`
	Deny           []savedEntry `json:"deny,omitempty"`
	Ask            []savedEntry `json:"ask,omitempty"`
	MCPTools       []string     `json:"allow_mcp_tools,omitempty"`
	ExtensionTools []string     `json:"allow_extension_tools,omitempty"`
}

type savedEntry struct {
	Words  []string `json:"words"`
	Prefix bool     `json:"prefix,omitempty"`
}

func (f *File) Update(ctx context.Context, configFile string, next func(known domain.Known) domain.Rules) error {
	key, err := realPath(configFile)
	if err != nil {
		return err
	}
	var lost error
	err = f.file.Renew(ctx, func(data []byte, found bool, refused error) ([]byte, error) {
		all := map[string]savedRules{}
		lost = refused
		if found {
			if err := json.Unmarshal(data, &all, json.RejectUnknownMembers(true)); err != nil {
				all, lost = map[string]savedRules{}, f.damaged(err)
			}
		}
		saved, seen := all[key]
		rules, err := saved.rules()
		if err != nil {
			seen, rules, lost = false, domain.Rules{}, f.damaged(err)
		}
		all[key] = savedOf(next(domain.Known{Rules: rules, Seen: seen, Lost: lost != nil}))
		dropGone(all, key)
		encoded, err := json.Marshal(all, json.Deterministic(true))
		if err != nil {
			return nil, fmt.Errorf("encoding %s: %w", fileLabel, err)
		}
		if encoded = append(encoded, '\n'); found && bytes.Equal(encoded, data) {
			return nil, nil
		}
		return encoded, nil
	})
	return errors.Join(lost, err)
}

func (f *File) damaged(err error) error {
	return fmt.Errorf("%s, %s, was damaged, so Zest started it anew: %w", fileLabel, f.file.Path(), err)
}

func realPath(file string) (string, error) {
	real, err := filepath.EvalSymlinks(file)
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return real, err
	}
	folder, err := filepath.EvalSymlinks(filepath.Dir(file))
	if errors.Is(err, fs.ErrNotExist) {
		return filepath.Clean(file), nil
	}
	return filepath.Join(folder, filepath.Base(file)), err
}

func dropGone(all map[string]savedRules, inUse string) {
	for file := range all {
		if file == inUse {
			continue
		}
		if _, err := os.Stat(file); errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			delete(all, file)
		}
	}
}

func savedOf(rules domain.Rules) savedRules {
	return savedRules{
		Kinds:          rules.Kinds.Names(),
		Allow:          savedEntries(rules.Allow),
		Deny:           savedEntries(rules.Deny),
		Ask:            savedEntries(rules.Ask),
		MCPTools:       rules.MCPTools,
		ExtensionTools: rules.ExtensionTools,
	}
}

func savedEntries(entries []domain.Entry) []savedEntry {
	out := make([]savedEntry, len(entries))
	for i, e := range entries {
		out[i] = savedEntry(e)
	}
	return out
}

func (s savedRules) rules() (domain.Rules, error) {
	out := domain.Rules{Allow: entriesOf(s.Allow), Deny: entriesOf(s.Deny), Ask: entriesOf(s.Ask), MCPTools: s.MCPTools, ExtensionTools: s.ExtensionTools}
	for _, name := range s.Kinds {
		kind, ok := asks.Named(name)
		if !ok {
			return domain.Rules{}, errors.New(asks.Unknown(name))
		}
		out.Kinds = append(out.Kinds, kind)
	}
	return out, nil
}

func entriesOf(saved []savedEntry) []domain.Entry {
	out := make([]domain.Entry, len(saved))
	for i, e := range saved {
		out[i] = domain.Entry(e)
	}
	return out
}
