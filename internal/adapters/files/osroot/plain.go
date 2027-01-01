package osroot

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"syscall"
)

type plainError struct {
	text string
	err  error
}

func (e *plainError) Error() string { return e.text }

func (e *plainError) Unwrap() error { return e.err }

func PlainWrite(err error) error {
	switch {
	case errors.Is(err, syscall.ENOSPC):
		return &plainError{"the disk is full", err}
	case errors.Is(err, syscall.EDQUOT):
		return &plainError{"your account's disk quota is used up", err}
	case errors.Is(err, syscall.EROFS):
		return &plainError{"the disk is read-only", err}
	case errors.Is(err, fs.ErrPermission):
		return &plainError{"your account has no permission to write in its folder", err}
	}
	return plainCause(err)
}

func plainReplace(err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return &plainError{"your account can write in its folder but not replace this file, which may be locked, protected by an access list or owned by another user", err}
	}
	return PlainWrite(err)
}

func plainCause(err error) error {
	if perr, ok := errors.AsType[*fs.PathError](err); ok {
		return withoutCall(err, perr, perr.Err)
	}
	if lerr, ok := errors.AsType[*os.LinkError](err); ok {
		return withoutCall(err, lerr, lerr.Err)
	}
	return err
}

func withoutCall(err, call, cause error) error {
	return &plainError{strings.Replace(err.Error(), call.Error(), cause.Error(), 1), err}
}
