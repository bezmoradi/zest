package configs

import (
	"bytes"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

var numberTooLarge = []string{"number is too large", "value out of range"}

func tooLargeKey(data []byte, de *toml.DecodeError) string {
	if !slices.ContainsFunc(numberTooLarge, func(problem string) bool { return strings.Contains(de.Error(), problem) }) {
		return ""
	}
	row, col := de.Position()
	line := 0
	for range row - 1 {
		line += bytes.IndexByte(data[line:], '\n') + 1
	}
	return numberKey(data, line+col-1)
}

func numberKey(data []byte, offset int) string {
	var p unstable.Parser
	p.Reset(data)
	var table []string
	for p.NextExpression() {
		e := p.Expression()
		switch e.Kind {
		case unstable.Table, unstable.ArrayTable:
			table = keyParts(e.Key())
		case unstable.KeyValue:
			if path, ok := numberPath(&p, e, offset); ok {
				return strings.Join(slices.Concat(table, path), ".")
			}
		}
	}
	return ""
}

func numberPath(p *unstable.Parser, node *unstable.Node, offset int) ([]string, bool) {
	switch node.Kind {
	case unstable.KeyValue:
		rest, ok := numberPath(p, node.Value(), offset)
		return slices.Concat(keyParts(node.Key()), rest), ok
	case unstable.Array, unstable.InlineTable:
		children := node.Children()
		for children.Next() {
			if path, ok := numberPath(p, children.Node(), offset); ok {
				return path, true
			}
		}
	case unstable.Integer, unstable.Float:
		at := p.Range(node.Data)
		return nil, offset >= int(at.Offset) && offset < int(at.Offset+at.Length)
	}
	return nil, false
}
