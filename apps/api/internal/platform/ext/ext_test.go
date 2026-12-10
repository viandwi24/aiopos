package ext_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/ext"
)

const tableSchema = `{
  "type": "object",
  "required": ["table_id"],
  "additionalProperties": false,
  "properties": {
    "table_id": {"type": "string", "pattern": "^[0-9a-f-]{36}$"},
    "area": {"type": "string", "maxLength": 20},
    "seats": {"type": "integer", "minimum": 1, "maximum": 50}
  }
}`

func validator(t *testing.T) *ext.Validator {
	t.Helper()
	v := ext.NewValidator()
	err := v.Declare("fnb.tables", map[string]json.RawMessage{ext.EntityOrder: json.RawMessage(tableSchema), ext.EntityOrderLine: nil})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Declare("loyalty.points", map[string]json.RawMessage{ext.EntityOrder: json.RawMessage(`{"type":"object"}`)}); err != nil {
		t.Fatal(err)
	}
	return v
}

var active = map[string]bool{"fnb.tables": true, "loyalty.points": true}

const tid = "0192f3c0-0000-7000-8000-000000000001"

func code(t *testing.T, err error, field string) string {
	t.Helper()
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code() != "ext_invalid" {
		t.Fatalf("want ext_invalid, got %v", err)
	}
	for _, f := range ae.Fields() {
		if f.Field == field {
			return f.Code
		}
	}
	t.Fatalf("no field %q in %v", field, ae.Fields())
	return ""
}

func TestValidate(t *testing.T) {
	v := validator(t)
	ok := []string{``, `{}`, `{"fnb.tables":{"table_id":"` + tid + `","area":"Teras","seats":4}}`, `{"loyalty.points":{}}`}
	for _, raw := range ok {
		if err := v.Validate(ext.EntityOrder, json.RawMessage(raw), active); err != nil {
			t.Errorf("%q: %v", raw, err)
		}
	}
	bad := []struct{ name, raw, field, code string }{
		{"not an object", `[1]`, "ext", "not_object"},
		{"null", `null`, "ext", "not_object"},
		{"unknown module", `{"nope.x":{}}`, "ext.nope.x", "unknown_module"},
		{"missing required", `{"fnb.tables":{"area":"x"}}`, "ext.fnb.tables", "schema"},
		{"extra property", `{"fnb.tables":{"table_id":"` + tid + `","color":"red"}}`, "ext.fnb.tables", "schema"},
		{"wrong type", `{"fnb.tables":{"table_id":"` + tid + `","seats":"4"}}`, "ext.fnb.tables", "schema"},
		{"not an integer", `{"fnb.tables":{"table_id":"` + tid + `","seats":2.5}}`, "ext.fnb.tables", "schema"},
		{"below minimum", `{"fnb.tables":{"table_id":"` + tid + `","seats":0}}`, "ext.fnb.tables", "schema"},
		{"too long", `{"fnb.tables":{"table_id":"` + tid + `","area":"` + strings.Repeat("a", 21) + `"}}`, "ext.fnb.tables", "schema"},
		{"bad pattern", `{"fnb.tables":{"table_id":"x"}}`, "ext.fnb.tables", "schema"},
		{"over 4 KB", `{"loyalty.points":{"note":"` + strings.Repeat("a", ext.MaxKeyBytes) + `"}}`, "ext.loyalty.points", "too_large"},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) {
			if got := code(t, v.Validate(ext.EntityOrder, json.RawMessage(c.raw), active), c.field); got != c.code {
				t.Fatalf("code %s, want %s", got, c.code)
			}
		})
	}
}

func TestInactiveModuleCannotWrite(t *testing.T) {
	v := validator(t)
	raw := json.RawMessage(`{"fnb.tables":{"table_id":"` + tid + `"}}`)
	err := v.Validate(ext.EntityOrder, raw, map[string]bool{"loyalty.points": true})
	if code(t, err, "ext.fnb.tables") != "module_not_active" {
		t.Fatal("a module that is off for the business must not write ext")
	}
}

func TestEntityNotDeclared(t *testing.T) {
	v := validator(t)
	raw := json.RawMessage(`{"fnb.tables":{"table_id":"` + tid + `"}}`)
	if code(t, v.Validate(ext.EntityOrderLine, raw, active), "ext.fnb.tables") != "not_declared" {
		t.Fatal("fnb.tables declared no schema for order lines")
	}
	if code(t, v.Validate(ext.EntityPayment, raw, active), "ext.fnb.tables") != "not_declared" {
		t.Fatal("fnb.tables declared nothing for payments")
	}
}

func TestOnlyOwnKey(t *testing.T) {
	before := json.RawMessage(`{"fnb.tables":{"table_id":"a"},"loyalty.points":{"n":1}}`)
	if err := ext.OnlyKey("fnb.tables", before, json.RawMessage(`{"fnb.tables":{"table_id":"b"},"loyalty.points":{"n":1}}`)); err != nil {
		t.Fatalf("changing the own key is allowed: %v", err)
	}
	if err := ext.OnlyKey("fnb.tables", before, json.RawMessage(`{"loyalty.points":{"n":1}}`)); err != nil {
		t.Fatalf("removing the own key is allowed: %v", err)
	}
	// Reordered keys and spacing are not a change.
	if err := ext.OnlyKey("fnb.tables", before, json.RawMessage(`{ "loyalty.points": { "n": 1 }, "fnb.tables": {"table_id":"a"} }`)); err != nil {
		t.Fatalf("formatting is not a change: %v", err)
	}
	for name, after := range map[string]string{
		"edit another key": `{"fnb.tables":{"table_id":"a"},"loyalty.points":{"n":2}}`,
		"drop another key": `{"fnb.tables":{"table_id":"a"}}`,
		"add another key":  `{"fnb.tables":{"table_id":"a"},"loyalty.points":{"n":1},"kds.screen":{}}`,
	} {
		if code(t, ext.OnlyKey("fnb.tables", before, json.RawMessage(after)), "ext."+firstForeign(name)) != "foreign_key" {
			t.Errorf("%s must be refused", name)
		}
	}
}

func firstForeign(name string) string {
	if name == "add another key" {
		return "kds.screen"
	}
	return "loyalty.points"
}

func TestDeclareRules(t *testing.T) {
	v := ext.NewValidator()
	if v.Declare("a.b", map[string]json.RawMessage{"customer": json.RawMessage(`{}`)}) == nil {
		t.Error("customers have no ext column")
	}
	if v.Declare("a.b", map[string]json.RawMessage{ext.EntityOrder: json.RawMessage(`{"type":"nope"}`)}) == nil {
		t.Error("an unknown type must not compile")
	}
	if v.Declare("a.b", map[string]json.RawMessage{ext.EntityOrder: json.RawMessage(`not json`)}) == nil {
		t.Error("a broken schema must not compile")
	}
	if err := v.Declare("a.b", nil); err != nil {
		t.Fatal(err)
	}
	if v.Declare("a.b", nil) == nil {
		t.Error("a module is declared once")
	}
}

func TestUnsupportedKeywordIsRefused(t *testing.T) {
	for _, kw := range []string{`{"oneOf":[{}]}`, `{"$ref":"#/x"}`, `{"format":"uuid"}`, `{"additionalProperties":{"type":"string"}}`} {
		if _, err := ext.Compile([]byte(kw)); err == nil {
			t.Errorf("%s: an unsupported keyword must fail loudly, not be ignored", kw)
		}
	}
	if _, err := ext.Compile([]byte(`{"title":"x","description":"y","$schema":"z","default":1}`)); err != nil {
		t.Errorf("annotation keywords are fine: %v", err)
	}
}

func TestSchemaTypesAndEnum(t *testing.T) {
	s, err := ext.Compile([]byte(`{"type":["string","null"],"enum":["a","b",null]}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []any{"a", nil} {
		if err := s.Validate(v); err != nil {
			t.Errorf("%v: %v", v, err)
		}
	}
	if s.Validate("c") == nil || s.Validate(json.Number("1")) == nil {
		t.Error("values outside the enum or type must fail")
	}
}
