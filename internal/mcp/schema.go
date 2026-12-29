package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

// schema is the small part of JSON Schema that the tools need. It is both sent
// to agents and used to check what they send.
type schema struct {
	Type        string     `json:"type"`
	Description string     `json:"description,omitempty"`
	Enum        []string   `json:"enum,omitempty"` // Not checked here: the board explains wrong values better.
	Properties  properties `json:"properties,omitempty"`
	Required    []string   `json:"required,omitempty"`
	Items       *schema    `json:"items,omitempty"`
}

type properties map[string]*schema

func object(required []string, p properties) *schema {
	return &schema{Type: "object", Required: required, Properties: p}
}

func text(description string) *schema {
	return &schema{Type: "string", Description: description}
}

func oneOf(description string, values ...string) *schema {
	return &schema{Type: "string", Description: description, Enum: values}
}

func list(description string, items *schema) *schema {
	return &schema{Type: "array", Description: description, Items: items}
}

// decode checks arguments against s and stores them in v. Its errors tell the
// agent how to correct the call. A null counts as left out.
func decode(arguments json.RawMessage, s *schema, v any) error {
	if len(arguments) == 0 {
		arguments = json.RawMessage("{}")
	}
	d := json.NewDecoder(bytes.NewReader(arguments))
	d.UseNumber()
	var value any
	if err := d.Decode(&value); err != nil {
		return invalid("The parameters aren't valid JSON: %v", err)
	}
	if _, err := d.Token(); err != io.EOF {
		return invalid("The parameters aren't valid JSON: there is text after them")
	}
	if value == nil {
		value = map[string]any{}
	}
	if err := s.check(value, ""); err != nil {
		return err
	}
	return json.Unmarshal(arguments, v)
}

// check returns the first problem in value. The path, such as
// "attachments[2].set", tells where value is, and is empty for the whole call.
func (s *schema) check(value any, path string) error {
	switch s.Type {
	case "object":
		fields, ok := value.(map[string]any)
		if !ok {
			return wrongType(path, "an object")
		}
		// Unknown names first: a misspelt name is why a required one is missing.
		for _, name := range slices.Sorted(maps.Keys(fields)) {
			if s.Properties[name] == nil {
				valid := slices.Sorted(maps.Keys(s.Properties))
				return invalid("Unknown parameter %q. Use: %s.", join(path, name), strings.Join(valid, ", "))
			}
		}
		for _, name := range s.Required {
			if fields[name] == nil {
				return invalid("The parameter %q is required.", join(path, name))
			}
		}
		for _, name := range slices.Sorted(maps.Keys(fields)) {
			if fields[name] == nil {
				continue
			}
			if err := s.Properties[name].check(fields[name], join(path, name)); err != nil {
				return err
			}
		}
	case "array":
		items, ok := value.([]any)
		if !ok {
			return wrongType(path, "a list")
		}
		for i, item := range items {
			if err := s.Items.check(item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case "string":
		if _, ok := value.(string); !ok {
			return wrongType(path, "text")
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return wrongType(path, "true or false")
		}
	case "integer":
		n, ok := value.(json.Number)
		if !ok {
			return wrongType(path, "a whole number")
		}
		if _, err := n.Int64(); err != nil {
			return wrongType(path, "a whole number")
		}
	}
	return nil
}

func wrongType(path, want string) error {
	if path == "" {
		return invalid("The parameters must be %s.", want)
	}
	return invalid("The parameter %q must be %s.", path, want)
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}
