package wire

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"strings"
)

func JSONProblem(err error) string {
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return "it ends too early"
	}
	if syntax, ok := errors.AsType[*jsontext.SyntacticError](err); ok {
		if errors.Is(syntax.Err, jsontext.ErrDuplicateName) {
			return fmt.Sprintf("it has the field %q twice", fieldName(syntax.JSONPointer))
		}
		return fmt.Sprintf("byte %d can't be there", syntax.ByteOffset+1)
	}
	if semantic, ok := errors.AsType[*json.SemanticError](err); ok {
		if field := fieldName(semantic.JSONPointer); field != "" {
			return fmt.Sprintf("the field %q has the wrong type", field)
		}
		return "it isn't a JSON object"
	}
	return err.Error()
}

func fieldName(pointer jsontext.Pointer) string {
	return strings.ReplaceAll(strings.TrimPrefix(string(pointer), "/"), "/", ".")
}
