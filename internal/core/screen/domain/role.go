package domain

import (
	"fmt"
	"slices"
)

type Role string

const (
	Plain     Role = "plain"
	Muted     Role = "muted"
	Active    Role = "active"
	Warning   Role = "warning"
	Good      Role = "good"
	FromUser  Role = "from-user"
	FromModel Role = "from-model"
	Code      Role = "code"
	Rule      Role = "rule"
	Failure   Role = "failure"
)

func givenRoles() []Role {
	return []Role{Plain, Muted, Active, Good, FromUser, FromModel, Code, Rule}
}

func knownRole(r Role) bool {
	return r == Warning || slices.Contains(givenRoles(), r)
}

func errUnknownRole(r Role) error {
	return fmt.Errorf("no role is called %q; the roles are %s", r, listed(givenRoles()))
}
