package main

import (
	"reflect"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const entryNameField = "Name"

func takeOwnChange[T any](inUse, before, after T) T {
	taken := inUse
	reflect.ValueOf(&taken).Elem().Set(takeOwnValue(reflect.ValueOf(inUse), reflect.ValueOf(before), reflect.ValueOf(after), false))
	return taken
}

func takeOwnValue(inUse, before, after reflect.Value, inEntry bool) reflect.Value {
	switch {
	case sameValue(before, after):
		return inUse
	case sameValue(inUse, before):
		return after
	}
	within := func(inUse, before, after reflect.Value) reflect.Value {
		return takeOwnValue(orZero(inUse, after.Type()), orZero(before, after.Type()), after, inEntry)
	}
	switch after.Kind() {
	case reflect.Struct:
		taken := reflect.New(after.Type()).Elem()
		taken.Set(inUse)
		for i := range after.NumField() {
			if after.Type().Field(i).IsExported() {
				taken.Field(i).Set(within(inUse.Field(i), before.Field(i), after.Field(i)))
			}
		}
		return taken
	case reflect.Map:
		return mapOf(after.Type(), agentdomain.TakeOwnKeys(valuesOf(inUse), valuesOf(before), valuesOf(after), sameValue, within))
	case reflect.Slice:
		switch {
		case inEntry:
			return after
		case hasName(after.Type().Elem()):
			return listOf(after.Type(), agentdomain.TakeOwnNamed(entriesOf(inUse), entriesOf(before), entriesOf(after), entryName, func(inUse, before, after reflect.Value) reflect.Value {
				return takeOwnValue(inUse, before, after, true)
			}))
		}
		return listOf(after.Type(), agentdomain.TakeOwnEntries(entriesOf(inUse), entriesOf(before), entriesOf(after), sameValue))
	}
	return after
}

func sameValue(a, b reflect.Value) bool {
	return reflect.DeepEqual(a.Interface(), b.Interface())
}

func orZero(v reflect.Value, t reflect.Type) reflect.Value {
	if v.IsValid() {
		return v
	}
	return reflect.Zero(t)
}

func hasName(t reflect.Type) bool {
	if t.Kind() != reflect.Struct {
		return false
	}
	name, found := t.FieldByName(entryNameField)
	return found && name.Type.Kind() == reflect.String
}

func entryName(entry reflect.Value) string {
	return entry.FieldByName(entryNameField).String()
}

func entriesOf(list reflect.Value) []reflect.Value {
	entries := make([]reflect.Value, list.Len())
	for i := range entries {
		entries[i] = list.Index(i)
	}
	return entries
}

func listOf(t reflect.Type, entries []reflect.Value) reflect.Value {
	return reflect.Append(reflect.Zero(t), entries...)
}

func valuesOf(table reflect.Value) map[any]reflect.Value {
	values := make(map[any]reflect.Value, table.Len())
	for _, key := range table.MapKeys() {
		values[key.Interface()] = table.MapIndex(key)
	}
	return values
}

func mapOf(t reflect.Type, values map[any]reflect.Value) reflect.Value {
	table := reflect.MakeMapWithSize(t, len(values))
	for key, value := range values {
		table.SetMapIndex(reflect.ValueOf(key), value)
	}
	return table
}
