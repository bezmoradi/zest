package toolinput

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
)

func Decode(raw []byte, maxBytes int, v any) error {
	if len(raw) > maxBytes {
		return fmt.Errorf("the input is %d bytes, over the %d-byte limit", len(raw), maxBytes)
	}
	err := json.Unmarshal(raw, v, json.RejectUnknownMembers(true))
	if err == nil {
		return nil
	}
	semantic, ok := errors.AsType[*json.SemanticError](err)
	if !ok {
		return notJSON(err)
	}
	field := strings.TrimPrefix(string(semantic.JSONPointer), "/")
	switch {
	case errors.Is(err, json.ErrUnknownName):
		names := inputFields(v)
		if len(names) == 1 {
			return fmt.Errorf("unknown field %q; the only field is %s", field, names[0])
		}
		return fmt.Errorf("unknown field %q; the fields are %s", field, strings.Join(names, ", "))
	case field == "":
		return errors.New("the input must be a JSON object")
	}
	return fmt.Errorf("%q must be %s", field, inputKind(semantic.GoType))
}

func notJSON(err error) error {
	syntax, ok := errors.AsType[*jsontext.SyntacticError](err)
	switch {
	case errors.Is(err, io.ErrUnexpectedEOF):
		return errors.New("the input isn't valid JSON: it ends too early")
	case !ok:
		return errors.New("the input can't be read as JSON")
	case errors.Is(syntax.Err, jsontext.ErrDuplicateName):
		return fmt.Errorf("the input has the field %q twice", strings.TrimPrefix(string(syntax.JSONPointer), "/"))
	}
	return fmt.Errorf("the input isn't valid JSON at byte %d", syntax.ByteOffset+1)
}

func inputFields(v any) []string {
	t := reflect.TypeOf(v)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	var names []string
	for f := range t.Fields() {
		if f.Anonymous {
			names = append(names, inputFields(reflect.New(f.Type).Interface())...)
			continue
		}
		if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); name != "" && name != "-" {
			names = append(names, name)
		}
	}
	return names
}

func inputKind(t reflect.Type) string {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil {
		return "of another type"
	}
	switch t.Kind() {
	case reflect.String:
		return "a string"
	case reflect.Bool:
		return "true or false"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "a whole number"
	}
	return "of another type"
}
