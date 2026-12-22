package toolinput

import (
	"errors"
	"strings"
)

const homeShorthand = "~"

func CheckPath(path string) error {
	if path == homeShorthand || strings.HasPrefix(path, homeShorthand+"/") {
		return errors.New(`"path" starts with ~, which stands for the home folder only in a shell: give a path relative to the project, or an absolute one; ./~ is a file or folder really named ~`)
	}
	return nil
}
