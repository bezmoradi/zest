package container

import "fmt"

type RefusalError struct{ msg string }

func (e *RefusalError) Error() string { return e.msg }

func refuse(format string, args ...any) error {
	return &RefusalError{msg: fmt.Sprintf(format, args...)}
}
