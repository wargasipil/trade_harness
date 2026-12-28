package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Schema is the subset of JSON Schema the loop checks tool args against:
// type, properties, required, enum, items and additionalProperties false.
// Other keywords are passed to the model but not checked here.
type Schema struct {
	Type                 string             `json:"type,omitempty"`
	Properties           map[string]*Schema `json:"properties,omitempty"`
	Required             []string           `json:"required,omitempty"`
	Enum                 []json.RawMessage  `json:"enum,omitempty"`
	Items                *Schema            `json:"items,omitempty"`
	AdditionalProperties *bool              `json:"-"`
}

// UnmarshalJSON reads additionalProperties only when it is a boolean.
func (s *Schema) UnmarshalJSON(b []byte) error {
	type plain Schema
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*s = Schema(p)
	var extra struct {
		AP json.RawMessage `json:"additionalProperties"`
	}
	if err := json.Unmarshal(b, &extra); err == nil && len(extra.AP) > 0 {
		var v bool
		if json.Unmarshal(extra.AP, &v) == nil {
			s.AdditionalProperties = &v
		}
	}
	return nil
}

// ValidateArgs checks a JSON value against a schema and returns the first
// problem in plain words (shown to the model so it can fix its call).
func ValidateArgs(schema json.RawMessage, value json.RawMessage) error {
	var s Schema
	if err := json.Unmarshal(schema, &s); err != nil {
		return fmt.Errorf("schema: %w", err)
	}
	if len(bytes.TrimSpace(value)) == 0 {
		value = json.RawMessage(`{}`)
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(value))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return fmt.Errorf("args are not valid JSON: %v", err)
	}
	return s.check("args", v)
}

func (s *Schema) check(path string, v any) error {
	if s == nil {
		return nil
	}
	if s.Type != "" && !typeOK(s.Type, v) {
		return fmt.Errorf("%s: want %s, got %s", path, s.Type, kind(v))
	}
	if len(s.Enum) > 0 {
		got, _ := json.Marshal(v)
		ok := false
		var opts []string
		for _, e := range s.Enum {
			var ev any
			d := json.NewDecoder(bytes.NewReader(e))
			d.UseNumber()
			_ = d.Decode(&ev)
			want, _ := json.Marshal(ev)
			opts = append(opts, string(want))
			if bytes.Equal(got, want) {
				ok = true
			}
		}
		if !ok {
			return fmt.Errorf("%s: %s is not one of %s", path, got, strings.Join(opts, ", "))
		}
	}
	switch x := v.(type) {
	case map[string]any:
		for _, r := range s.Required {
			if _, ok := x[r]; !ok {
				return fmt.Errorf("%s: missing required field %q", path, r)
			}
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			ps, known := s.Properties[k]
			if !known {
				if s.AdditionalProperties != nil && !*s.AdditionalProperties {
					return fmt.Errorf("%s: unknown field %q", path, k)
				}
				continue
			}
			if err := ps.check(path+"."+k, x[k]); err != nil {
				return err
			}
		}
	case []any:
		for i, e := range x {
			if err := s.Items.check(fmt.Sprintf("%s[%d]", path, i), e); err != nil {
				return err
			}
		}
	}
	return nil
}

func typeOK(t string, v any) bool {
	switch t {
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "null":
		return v == nil
	case "number":
		_, ok := v.(json.Number)
		return ok
	case "integer":
		n, ok := v.(json.Number)
		if !ok {
			return false
		}
		_, err := n.Int64()
		return err == nil
	}
	return true // a type this subset does not check
}

func kind(v any) string {
	switch v.(type) {
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case bool:
		return "boolean"
	case json.Number:
		return "number"
	case nil:
		return "null"
	}
	return fmt.Sprintf("%T", v)
}
