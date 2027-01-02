package domain

import (
	"fmt"
	"slices"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type ExtensionResourcesAsk struct {
	MemoryMiB      *int
	TimeoutSeconds *int
	MaxInputBytes  *int
}

func (a ExtensionResourcesAsk) Resources() (ExtensionResources, error) {
	for _, field := range []struct {
		name     string
		value    *int
		low, top int
	}{
		{"memory_mib", a.MemoryMiB, minExtensionMemoryMiB, MaxExtensionMemoryMiB},
		{"timeout_seconds", a.TimeoutSeconds, minExtensionTimeout, maxExtensionTimeout},
		{"max_input_bytes", a.MaxInputBytes, MinExtensionInputBytes, maxExtensionInputBytes},
	} {
		if field.value == nil {
			return ExtensionResources{}, fmt.Errorf("describe's resources have no %s", field.name)
		}
		if *field.value < field.low || *field.value > field.top {
			return ExtensionResources{}, fmt.Errorf("describe's resources.%s is %d; it must be %s to %s", field.name, *field.value, permission.GroupDigits(uint64(field.low)), permission.GroupDigits(uint64(field.top)))
		}
	}
	return ExtensionResources{MemoryMiB: *a.MemoryMiB, TimeoutSeconds: *a.TimeoutSeconds, MaxInputBytes: *a.MaxInputBytes}, nil
}

func CheckExtensionToolCount(count int) error {
	if count < 1 || count > maxExtensionTools {
		return fmt.Errorf("describe declares %d tools; it may declare 1 to %d", count, maxExtensionTools)
	}
	return nil
}

func CheckExtensionTool(tool ExtensionTool, before []ExtensionTool) error {
	if !validExtensionToolName(tool.Name) {
		return fmt.Errorf("describe's tool name %q must be 1 to %d lowercase letters, digits and _, starting with a letter, without __", ExtensionShown(tool.Name), maxExtensionToolName)
	}
	if slices.ContainsFunc(before, func(other ExtensionTool) bool { return other.Name == tool.Name }) {
		return fmt.Errorf("describe names the tool %s twice", tool.Name)
	}
	if size := len(tool.Description); size < 1 || size > maxExtensionToolText {
		return fmt.Errorf("describe's tool %s has a description of %d bytes; it must be 1 to %s", tool.Name, size, permission.GroupDigits(maxExtensionToolText))
	}
	if size := len(tool.InputSchema); size > maxExtensionToolSchema {
		return fmt.Errorf("describe's tool %s has an input_schema of %s bytes; it may have at most %s", tool.Name, permission.GroupDigits(uint64(size)), permission.GroupDigits(maxExtensionToolSchema))
	}
	return nil
}
