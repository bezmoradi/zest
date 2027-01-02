package wire

import "encoding/json/jsontext"

func ReadableInput(input []byte) bool {
	written := jsontext.Value(input)
	return written.Kind() == '{' && written.IsValid()
}

func CallInput(input []byte) jsontext.Value {
	if ReadableInput(input) {
		return jsontext.Value(input)
	}
	return jsontext.Value("{}")
}
