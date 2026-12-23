package gitdir

import (
	"context"
	"path"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	mostNumerator = 9
	mostOfFolder  = 10
)

func (r *Repo) Largest(ctx context.Context) (domain.Largest, error) {
	release, err := r.hold(ctx)
	if err != nil {
		return domain.Largest{}, err
	}
	g, err := r.open(ctx)
	release()
	if err != nil {
		return domain.Largest{}, err
	}
	sizes := map[string]int64{}
	inside := map[string]map[string]bool{}
	err = r.eachSize(ctx, g, func(name string, size int64) error {
		for name != "." {
			folder := path.Dir(name)
			if inside[folder] == nil {
				inside[folder] = map[string]bool{}
			}
			inside[folder][name] = true
			sizes[name] += size
			name = folder
		}
		return nil
	})
	if err != nil {
		return domain.Largest{}, err
	}
	largest := domain.Largest{}
	for at := "."; ; {
		next := ""
		for name := range inside[at] {
			if next == "" || sizes[name] > sizes[next] || sizes[name] == sizes[next] && name < next {
				next = name
			}
		}
		if next == "" || at != "." && sizes[next]*mostOfFolder < sizes[at]*mostNumerator {
			break
		}
		largest = domain.Largest{Path: next, Size: sizes[next]}
		at = next
	}
	if len(inside[largest.Path]) > 0 {
		largest.Path += "/"
	}
	return largest, nil
}
