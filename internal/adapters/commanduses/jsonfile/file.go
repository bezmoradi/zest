package jsonfile

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"path/filepath"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/privatefile"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
)

const (
	fileName  = "command-uses.json"
	fileLabel = "the file that counts your commands"
)

type File struct {
	file *privatefile.File
}

var _ ports.CommandUses = (*File)(nil)

func New(dir string) *File {
	return &File{file: privatefile.New(filepath.Join(dir, fileName), fileLabel, privatefile.Limit{Bytes: 1 << 20, Words: "1 MiB"})}
}

func (f *File) Load() (domain.CommandUses, error) {
	data, found, err := f.file.Read()
	if err != nil {
		return nil, err
	}
	return f.decode(data, found)
}

func (f *File) Count(ctx context.Context, name string, at time.Time) (domain.CommandUses, error) {
	var counted domain.CommandUses
	err := f.file.Update(ctx, func(data []byte, found bool) ([]byte, error) {
		uses, err := f.decode(data, found)
		if err != nil {
			return nil, err
		}
		counted = uses.With(name, at.UTC().Truncate(time.Millisecond))
		encoded, err := json.Marshal(counted, json.Deterministic(true))
		if err != nil {
			return nil, fmt.Errorf("encoding %s: %w", fileLabel, err)
		}
		return append(encoded, '\n'), nil
	})
	if err != nil {
		return nil, err
	}
	return counted, nil
}

func (f *File) decode(data []byte, found bool) (domain.CommandUses, error) {
	uses := domain.CommandUses{}
	if !found {
		return uses, nil
	}
	if err := json.Unmarshal(data, &uses); err != nil {
		return nil, fmt.Errorf("%s, %s, is damaged; delete it and Zest starts counting again: %w", fileLabel, f.file.Path(), err)
	}
	return uses, nil
}
