package domain

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strings"
)

const programName = "zest"

var (
	ErrPackage          = errors.New("isn't laid out as Zest's release archives are")
	ErrPackageTooLarge  = errors.New("unpacks to more than the most Zest reads from a release archive")
	ErrChecksumMismatch = errors.New("doesn't match the SHA-256 the release's SHA256SUMS lists")
	ErrNotWritable      = errors.New("can't write in the folder that holds zest")
)

func ReadProgram(archive []byte, pkg string, limit int64) ([]byte, error) {
	unzipped, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPackage, err)
	}
	bounded := &boundedReader{r: unzipped, left: limit}
	entries := tar.NewReader(bounded)
	files := map[string][]byte{}
	modes := map[string]int64{}
	sawFolder := false
	for {
		header, err := entries.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, packageError(bounded, err)
		}
		name, inPackage := strings.CutPrefix(header.Name, pkg+"/")
		_, seen := files[name]
		switch {
		case header.Typeflag == tar.TypeDir && header.Name == pkg+"/" && !sawFolder:
			sawFolder = true
		case header.Typeflag == tar.TypeReg && inPackage && plainFileName(name) && !seen:
			data, err := io.ReadAll(entries)
			if err != nil {
				return nil, packageError(bounded, err)
			}
			files[name] = data
			modes[name] = header.Mode
		default:
			return nil, fmt.Errorf("%w: it holds %q, which isn't one file in %s/", ErrPackage, header.Name, pkg)
		}
	}
	if err := unzipped.Close(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPackage, err)
	}
	return checkPackage(files, modes, pkg)
}

func checkPackage(files map[string][]byte, modes map[string]int64, pkg string) ([]byte, error) {
	listing, ok := files[ChecksumsName]
	if !ok {
		return nil, fmt.Errorf("%w: it holds no %s/%s", ErrPackage, pkg, ChecksumsName)
	}
	sums, err := ParseChecksums(listing)
	if err != nil {
		return nil, fmt.Errorf("%w: its %s/%s %w", ErrPackage, pkg, ChecksumsName, err)
	}
	if _, ok := sums[programName]; !ok {
		return nil, fmt.Errorf("%w: its %s/%s doesn't list %s", ErrPackage, pkg, ChecksumsName, programName)
	}
	for name, want := range sums {
		data, ok := files[name]
		if !ok {
			return nil, fmt.Errorf("%w: its %s/%s lists %s, which it doesn't hold", ErrPackage, pkg, ChecksumsName, name)
		}
		if sha256.Sum256(data) != want {
			return nil, fmt.Errorf("%w: its %s/%s doesn't match the SHA-256 its %s lists", ErrPackage, pkg, name, ChecksumsName)
		}
	}
	if modes[programName]&0o111 == 0 {
		return nil, fmt.Errorf("%w: its %s/%s isn't executable", ErrPackage, pkg, programName)
	}
	return files[programName], nil
}

func packageError(bounded *boundedReader, err error) error {
	if bounded.over {
		return ErrPackageTooLarge
	}
	return fmt.Errorf("%w: %w", ErrPackage, err)
}

type boundedReader struct {
	r    io.Reader
	left int64
	over bool
}

func (b *boundedReader) Read(p []byte) (int, error) {
	if b.left <= 0 {
		b.over = true
		return 0, ErrPackageTooLarge
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.r.Read(p)
	b.left -= int64(n)
	return n, err
}
