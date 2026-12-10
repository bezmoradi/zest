package domain

import "errors"

var (
	ErrDraft        = errors.New("the latest release is a draft")
	ErrPrerelease   = errors.New("the latest release is a prerelease")
	ErrNotAVersion  = errors.New("the latest release's tag isn't a version vMAJOR.MINOR.PATCH")
	ErrNoStampSaved = errors.New("couldn't record the time of the check")
)

type Release struct {
	Tag        string
	Draft      bool
	Prerelease bool
}

func (r Release) Version() (Version, error) {
	switch {
	case r.Draft:
		return Version{}, ErrDraft
	case r.Prerelease:
		return Version{}, ErrPrerelease
	}
	v, ok := ParseReleaseTag(r.Tag)
	if !ok {
		return Version{}, ErrNotAVersion
	}
	return v, nil
}
