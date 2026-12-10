package ext

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Schema is a compiled JSON Schema subset, enough for module metadata: type, enum, properties,
// required, additionalProperties (boolean), items, minLength, maxLength, pattern, minimum, maximum,
// minItems, maxItems. A keyword outside the subset is a compile error, never silently ignored: an
// author must not believe a constraint is enforced when it is not.
type Schema struct {
	types      []string
	enum       []any
	props      map[string]*Schema
	required   []string
	noExtra    bool
	items      *Schema
	minLen     *int
	maxLen     *int
	pattern    *regexp.Regexp
	min, max   *float64
	minI, maxI *int
}

var ignoredKeywords = map[string]bool{
	"$schema": true, "$id": true, "title": true, "description": true, "default": true, "examples": true,
}

// Compile parses a schema document.
func Compile(raw []byte) (*Schema, error) {
	var doc any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("schema is not JSON: %w", err)
	}
	return compileNode(doc, "$")
}

func compileNode(v any, at string) (*Schema, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: a schema must be an object", at)
	}
	s := &Schema{}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		val := m[k]
		switch {
		case ignoredKeywords[k]:
		case k == "type":
			switch t := val.(type) {
			case string:
				s.types = []string{t}
			case []any:
				for _, x := range t {
					str, _ := x.(string)
					s.types = append(s.types, str)
				}
			default:
				return nil, fmt.Errorf("%s.type: a name or a list of names", at)
			}
			for _, t := range s.types {
				switch t {
				case "object", "array", "string", "number", "integer", "boolean", "null":
				default:
					return nil, fmt.Errorf("%s.type: unknown type %q", at, t)
				}
			}
		case k == "enum":
			list, ok := val.([]any)
			if !ok || len(list) == 0 {
				return nil, fmt.Errorf("%s.enum: a non-empty list", at)
			}
			s.enum = list
		case k == "properties":
			props, ok := val.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s.properties: an object", at)
			}
			s.props = map[string]*Schema{}
			for name, p := range props {
				c, err := compileNode(p, at+".properties."+name)
				if err != nil {
					return nil, err
				}
				s.props[name] = c
			}
		case k == "required":
			list, ok := val.([]any)
			if !ok {
				return nil, fmt.Errorf("%s.required: a list of names", at)
			}
			for _, x := range list {
				name, ok := x.(string)
				if !ok {
					return nil, fmt.Errorf("%s.required: a list of names", at)
				}
				s.required = append(s.required, name)
			}
		case k == "additionalProperties":
			b, ok := val.(bool)
			if !ok {
				return nil, fmt.Errorf("%s.additionalProperties: only true or false is supported", at)
			}
			s.noExtra = !b
		case k == "items":
			c, err := compileNode(val, at+".items")
			if err != nil {
				return nil, err
			}
			s.items = c
		case k == "minLength", k == "maxLength", k == "minItems", k == "maxItems":
			n, err := wholeNumber(val)
			if err != nil {
				return nil, fmt.Errorf("%s.%s: %w", at, k, err)
			}
			switch k {
			case "minLength":
				s.minLen = &n
			case "maxLength":
				s.maxLen = &n
			case "minItems":
				s.minI = &n
			default:
				s.maxI = &n
			}
		case k == "pattern":
			str, ok := val.(string)
			if !ok {
				return nil, fmt.Errorf("%s.pattern: a string", at)
			}
			re, err := regexp.Compile(str)
			if err != nil {
				return nil, fmt.Errorf("%s.pattern: %w", at, err)
			}
			s.pattern = re
		case k == "minimum" || k == "maximum":
			n, ok := val.(json.Number)
			if !ok {
				return nil, fmt.Errorf("%s.%s: a number", at, k)
			}
			f, _ := n.Float64()
			if k == "minimum" {
				s.min = &f
			} else {
				s.max = &f
			}
		default:
			return nil, fmt.Errorf("%s: keyword %q is not supported (see internal/platform/ext)", at, k)
		}
	}
	return s, nil
}

func wholeNumber(v any) (int, error) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, errors.New("a whole number")
	}
	i, err := n.Int64()
	if err != nil || i < 0 {
		return 0, errors.New("a non-negative whole number")
	}
	return int(i), nil
}

// Validate checks a decoded JSON value (decode with UseNumber). It returns the first problem as
// "path: what is wrong", with a path such as $.table_id.
func (s *Schema) Validate(v any) error { return s.check(v, "$") }

func (s *Schema) check(v any, at string) error {
	if len(s.types) > 0 && !s.typeMatches(v) {
		return fmt.Errorf("%s: must be %s", at, strings.Join(s.types, " or "))
	}
	if len(s.enum) > 0 {
		found := false
		for _, e := range s.enum {
			if sameJSON(e, v) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%s: not one of the allowed values", at)
		}
	}
	switch t := v.(type) {
	case map[string]any:
		for _, name := range s.required {
			if _, ok := t[name]; !ok {
				return fmt.Errorf("%s.%s: is required", at, name)
			}
		}
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if p, ok := s.props[k]; ok {
				if err := p.check(t[k], at+"."+k); err != nil {
					return err
				}
			} else if s.noExtra {
				return fmt.Errorf("%s.%s: is not allowed", at, k)
			}
		}
	case []any:
		if s.minI != nil && len(t) < *s.minI {
			return fmt.Errorf("%s: needs at least %d items", at, *s.minI)
		}
		if s.maxI != nil && len(t) > *s.maxI {
			return fmt.Errorf("%s: at most %d items", at, *s.maxI)
		}
		if s.items != nil {
			for i, x := range t {
				if err := s.items.check(x, fmt.Sprintf("%s[%d]", at, i)); err != nil {
					return err
				}
			}
		}
	case string:
		n := utf8.RuneCountInString(t)
		if s.minLen != nil && n < *s.minLen {
			return fmt.Errorf("%s: shorter than %d characters", at, *s.minLen)
		}
		if s.maxLen != nil && n > *s.maxLen {
			return fmt.Errorf("%s: longer than %d characters", at, *s.maxLen)
		}
		if s.pattern != nil && !s.pattern.MatchString(t) {
			return fmt.Errorf("%s: does not match the required pattern", at)
		}
	case json.Number:
		f, _ := t.Float64()
		if s.min != nil && f < *s.min {
			return fmt.Errorf("%s: below the minimum %v", at, *s.min)
		}
		if s.max != nil && f > *s.max {
			return fmt.Errorf("%s: above the maximum %v", at, *s.max)
		}
	}
	return nil
}

func (s *Schema) typeMatches(v any) bool {
	for _, t := range s.types {
		switch t {
		case "object":
			if _, ok := v.(map[string]any); ok {
				return true
			}
		case "array":
			if _, ok := v.([]any); ok {
				return true
			}
		case "string":
			if _, ok := v.(string); ok {
				return true
			}
		case "boolean":
			if _, ok := v.(bool); ok {
				return true
			}
		case "null":
			if v == nil {
				return true
			}
		case "number":
			if _, ok := v.(json.Number); ok {
				return true
			}
		case "integer":
			if n, ok := v.(json.Number); ok {
				f, err := n.Float64()
				if err == nil && f == math.Trunc(f) && !math.IsInf(f, 0) {
					return true
				}
			}
		}
	}
	return false
}

func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}
