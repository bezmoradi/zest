package main

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

const (
	publishedSchema = "docs/reference/jsonl.schema.json"
	strictSchema    = "proctor/main/schemas/jsonl-v1.strict.schema.json"
)

type schemaNode struct {
	Const      any                   `json:"const"`
	Properties map[string]schemaNode `json:"properties"`
	Items      *schemaNode           `json:"items"`
	AnyOf      []schemaNode          `json:"anyOf"`
	OneOf      []schemaNode          `json:"oneOf"`
}

func checkSchemas(root string) ([]string, error) {
	published, err := recordFields(root, publishedSchema)
	if err != nil {
		return nil, err
	}
	strict, err := recordFields(root, strictSchema)
	if err != nil {
		return nil, err
	}
	problems := append(missingFields(published, strict, strictSchema), missingFields(strict, published, publishedSchema)...)
	fmt.Fprintf(os.Stderr, "repocheck schemas: %d field(s) compared\n", len(published))
	return problems, nil
}

func missingFields(from, in map[string]bool, name string) []string {
	var problems []string
	for _, field := range slices.Sorted(maps.Keys(from)) {
		if !in[field] {
			problems = append(problems, fmt.Sprintf("%s: lacks %s, which the other JSON Lines schema has", name, field))
		}
	}
	return problems
}

func recordFields(root, name string) (map[string]bool, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		return nil, err
	}
	var schema schemaNode
	if err := json.Unmarshal(data, &schema); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	fields := map[string]bool{}
	for _, record := range slices.Concat(schema.AnyOf, schema.OneOf) {
		if kind, ok := record.Properties["type"].Const.(string); ok {
			record.collect(kind, fields)
		}
	}
	if len(fields) == 0 {
		return nil, fmt.Errorf("%s: no record type with a const type found", name)
	}
	return fields, nil
}

func (n schemaNode) collect(path string, fields map[string]bool) {
	for name, property := range n.Properties {
		fields[path+"."+name] = true
		property.collect(path+"."+name, fields)
	}
	if n.Items != nil {
		n.Items.collect(path, fields)
	}
	for _, choice := range slices.Concat(n.AnyOf, n.OneOf) {
		choice.collect(path, fields)
	}
}
