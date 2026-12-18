package container

import (
	"fmt"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/contain"
)

func checkMountPath(p string) error {
	if strings.ContainsAny(p, ",\"\n\r\x00") {
		return fmt.Errorf("%q can't be mounted into a container: its path holds a comma, a quote or a line break", p)
	}
	return nil
}

func mountsBeneath(root string) ([]string, error) {
	points, err := mountPoints()
	if err != nil {
		return nil, err
	}
	var found []string
	for _, point := range points {
		if point != root && contain.Within(root, point) && !slices.Contains(found, point) {
			found = append(found, point)
		}
	}
	return found, nil
}
