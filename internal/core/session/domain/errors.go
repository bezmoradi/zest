package domain

import "errors"

var (
	ErrNoneToContinue = errors.New("no session to continue")
	ErrLocked         = errors.New("in use by another Zest process")
	ErrNotFound       = errors.New("no such session")
	ErrNewerSchema    = errors.New("written by a newer version of Zest")
	ErrDamaged        = errors.New("damaged")
	ErrInvalidID      = errors.New("not a valid session ID")
	ErrJournalStopped = errors.New("the journal takes no more records")
)
