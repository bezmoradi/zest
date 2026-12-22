package services

import (
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/bezmoradi/zest/internal/core/releases/domain"
	"github.com/bezmoradi/zest/internal/core/releases/ports"
)

const (
	maxChecksumsSize = 64 << 10
	maxArchiveSize   = 128 << 20
	maxUnpackedSize  = 512 << 20
)

type Updater struct {
	checker  *Checker
	assets   ports.AssetSource
	program  ports.Program
	platform domain.Platform
}

func NewUpdater(source ports.ReleaseSource, assets ports.AssetSource, program ports.Program, current domain.Version, platform domain.Platform) *Updater {
	return &Updater{checker: NewChecker(source, current), assets: assets, program: program, platform: platform}
}

func (u *Updater) Update(ctx context.Context, downloading func(domain.Version) error) (domain.Outcome, error) {
	if err := u.platform.CheckReleased(); err != nil {
		return domain.Outcome{}, err
	}
	outcome, err := u.checker.Check(ctx)
	if err != nil || !outcome.Newer {
		return outcome, err
	}
	if err := u.program.CheckWritable(); err != nil {
		return outcome, err
	}
	if err := downloading(outcome.Latest); err != nil {
		return outcome, err
	}
	listing, err := u.assets.Asset(ctx, outcome.Latest, domain.ChecksumsName, maxChecksumsSize)
	if err != nil {
		return outcome, err
	}
	sums, err := domain.ParseChecksums(listing)
	if err != nil {
		return outcome, fmt.Errorf("the %s of %s %w", domain.ChecksumsName, outcome.Latest, err)
	}
	name := domain.ArchiveName(outcome.Latest, u.platform)
	want, ok := sums[name]
	if !ok {
		return outcome, fmt.Errorf("the %s of %s doesn't list %s", domain.ChecksumsName, outcome.Latest, name)
	}
	archive, err := u.assets.Asset(ctx, outcome.Latest, name, maxArchiveSize)
	if err != nil {
		return outcome, err
	}
	if sha256.Sum256(archive) != want {
		return outcome, fmt.Errorf("%s %w", name, domain.ErrChecksumMismatch)
	}
	program, err := domain.ReadProgram(archive, domain.PackageName(outcome.Latest, u.platform), maxUnpackedSize)
	if err != nil {
		return outcome, fmt.Errorf("%s %w", name, err)
	}
	return outcome, u.program.Replace(program)
}
