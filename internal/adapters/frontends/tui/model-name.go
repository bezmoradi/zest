package tui

import "strings"

const VendorPrefix = "Claude "

func (m *model) friendlyModel(id string) string {
	return strings.TrimPrefix(m.modelName(id), VendorPrefix)
}

func (m *model) exportModelName(id string) string {
	return strings.TrimPrefix(m.configuredName(id), VendorPrefix)
}
