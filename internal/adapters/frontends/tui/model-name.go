package tui

import "strings"

const vendorPrefix = "Claude "

func (m *model) friendlyModel(id string) string {
	return strings.TrimPrefix(m.modelName(id), vendorPrefix)
}

func (m *model) exportModelName(id string) string {
	return strings.TrimPrefix(m.configuredName(id), vendorPrefix)
}
