// Package ext checks the ext column of orders, order lines and payments
// (docs/architecture/module-system.md section 3.1).
//
// ext is one JSON object with one key per module: {"fnb.tables": {"table_id": "...", "area": "Teras"}}.
// A module writes only its own key, the key must belong to a module that is active for the business,
// its value must match the schema the module declared, and it may not exceed 4 KB. The core never
// reads ext to decide anything; it only keeps it valid.
package ext

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"sync"

	"pos/api/internal/platform/apperr"
)

// MaxKeyBytes is the size limit of one module's value on one row.
const MaxKeyBytes = 4 << 10

// Entities that have an ext column.
const (
	EntityOrder     = "order"
	EntityOrderLine = "order_line"
	EntityPayment   = "payment"
)

// IsEntity reports whether name is an entity with an ext column.
func IsEntity(name string) bool {
	return name == EntityOrder || name == EntityOrderLine || name == EntityPayment
}

// Problem codes (api-conventions.md section 3). Codes never change once released.
var (
	ErrInvalid = apperr.New(apperr.KindUnprocessable, "ext_invalid", "Data tambahan tidak valid")
)

// Validator knows which module may write which entity and with what shape.
type Validator struct {
	mu      sync.RWMutex
	modules map[string]map[string]*Schema // module -> entity -> schema (nil: declared, no ext)
}

// NewValidator returns an empty validator.
func NewValidator() *Validator { return &Validator{modules: map[string]map[string]*Schema{}} }

// Declare registers a module's ext schemas. entities maps an entity to its schema document; an
// entity that is missing, or has an empty document, means the module stores nothing there.
func (v *Validator) Declare(module string, entities map[string]json.RawMessage) error {
	compiled := map[string]*Schema{}
	for entity, raw := range entities {
		if !IsEntity(entity) {
			return fmt.Errorf("ext: module %s: %q has no ext column", module, entity)
		}
		if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
			continue
		}
		s, err := Compile(raw)
		if err != nil {
			return fmt.Errorf("ext: module %s, %s: %w", module, entity, err)
		}
		compiled[entity] = s
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, dup := v.modules[module]; dup {
		return fmt.Errorf("ext: module %s is already declared", module)
	}
	v.modules[module] = compiled
	return nil
}

// Validate checks the ext value for entity. active holds the keys of the modules that are on for
// the business. An empty ext ("" or {}) is always valid.
func (v *Validator) Validate(entity string, raw json.RawMessage, active map[string]bool) error {
	obj, err := decodeObject(raw)
	if err != nil {
		return ErrInvalid.WithField("ext", "not_object", "ext harus berupa objek JSON")
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	keys := sortedKeys(obj)
	for _, key := range keys {
		field := "ext." + key
		schemas, known := v.modules[key]
		switch {
		case !known:
			return ErrInvalid.WithField(field, "unknown_module", "tidak ada modul dengan kunci ini")
		case !active[key]:
			return ErrInvalid.WithField(field, "module_not_active", "modul tidak aktif untuk usaha ini")
		}
		schema, declared := schemas[entity]
		if !declared {
			return ErrInvalid.WithField(field, "not_declared", "modul tidak menyimpan data di sini")
		}
		if len(obj[key]) > MaxKeyBytes {
			return ErrInvalid.WithField(field, "too_large", fmt.Sprintf("lebih dari %d byte", MaxKeyBytes))
		}
		var val any
		dec := json.NewDecoder(bytes.NewReader(obj[key]))
		dec.UseNumber()
		if err := dec.Decode(&val); err != nil {
			return ErrInvalid.WithField(field, "not_json", "bukan JSON yang sah")
		}
		if err := schema.Validate(val); err != nil {
			return ErrInvalid.WithField(field, "schema", err.Error())
		}
	}
	return nil
}

// OnlyKey checks that a module changed nothing but its own key: every other key is identical in
// before and after (module-system.md section 3.1: "modul hanya boleh menulis di kuncinya sendiri").
func OnlyKey(module string, before, after json.RawMessage) error {
	b, err := decodeObject(before)
	if err != nil {
		return ErrInvalid.WithField("ext", "not_object", "ext lama bukan objek JSON")
	}
	a, err := decodeObject(after)
	if err != nil {
		return ErrInvalid.WithField("ext", "not_object", "ext harus berupa objek JSON")
	}
	for _, key := range union(b, a) {
		if key == module {
			continue
		}
		if !sameValue(b[key], a[key]) {
			return ErrInvalid.WithField("ext."+key, "foreign_key", "modul hanya boleh mengubah kuncinya sendiri")
		}
	}
	return nil
}

func decodeObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]json.RawMessage{}, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, fmt.Errorf("not an object")
	}
	return obj, nil
}

func sortedKeys(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func union(a, b map[string]json.RawMessage) []string {
	seen := map[string]bool{}
	for k := range a {
		seen[k] = true
	}
	for k := range b {
		seen[k] = true
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sameValue(a, b json.RawMessage) bool {
	if len(a) == 0 || len(b) == 0 {
		return len(a) == len(b)
	}
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}
