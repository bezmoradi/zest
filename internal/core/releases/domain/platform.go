package domain

import (
	"fmt"
	"slices"
)

type Platform struct {
	OS   string
	Arch string
}

var releasedPlatforms = []Platform{
	{OS: "linux", Arch: "amd64"},
	{OS: "linux", Arch: "arm64"},
	{OS: "darwin", Arch: "amd64"},
	{OS: "darwin", Arch: "arm64"},
}

func (p Platform) String() string {
	return p.OS + "/" + p.Arch
}

func (p Platform) CheckReleased() error {
	if slices.Contains(releasedPlatforms, p) {
		return nil
	}
	return fmt.Errorf("this is %s, and Zest's releases are built only for linux/amd64, linux/arm64, darwin/amd64 and darwin/arm64", p)
}

func PackageName(v Version, p Platform) string {
	return "zest-" + v.Number() + "-" + p.OS + "-" + p.Arch
}

func ArchiveName(v Version, p Platform) string {
	return PackageName(v, p) + ".tar.gz"
}
