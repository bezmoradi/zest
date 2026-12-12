package tui

import "strings"

const vendorPrefix = "Claude "

func (m *model) friendlyModel(id string) string {
	return strings.TrimPrefix(m.modelName(id), vendorPrefix)
}
