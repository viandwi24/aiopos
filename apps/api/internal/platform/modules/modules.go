// Package modules is the registry of modules compiled into the server
// (docs/architecture/module-system.md, ADR-0010). A module is a Go package under internal/modules
// that registers a Manifest and its event subscriptions at startup; whether it runs for a business
// is decided by business_modules, not by the registry. The MVP ships the foundation only: the
// registry is empty until the first module (tables, phase 2).
package modules

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"sync"

	"pos/api/internal/platform/events"
	"pos/api/internal/platform/ext"
)

// Slots are the places in the cashier and admin UI that a module may fill (module-system.md 3.4).
// The frontend registry uses the same names.
var Slots = []string{
	"cashier.nav", "cashier.order_header", "cashier.line_actions", "cashier.order_actions",
	"cashier.payment_panel", "cashier.after_payment", "cashier.bill_list", "admin.nav", "admin.settings", "owner.home_cards",
	"cashier.product_unit_picker",
}

var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9]*(\.[a-z][a-z0-9_]*)+$`)

// Manifest is the machine-readable part of a module (module-system.md section 2).
type Manifest struct {
	Key         string
	Name        string
	Version     int
	DependsOn   []string
	Plans       []string
	TrialDays   int
	Permissions []string
	// Ext maps an entity (order, order_line, payment) to a JSON Schema for orders.ext[Key].
	// Missing or empty: the module stores nothing there.
	Ext        map[string]json.RawMessage
	Subscribes []string          // event types the module reacts to
	Publishes  []string          // event types the module announces
	UISlots    map[string]string // slot -> component name
}

// Subscription is a module's reaction to events. Name is local to the module.
type Subscription struct {
	Name   string
	Types  []string
	Handle events.Handler
}

// Module is what a module package registers.
type Module struct {
	Manifest      Manifest
	Subscriptions []Subscription
}

// Registry holds the registered modules.
type Registry struct {
	mu    sync.RWMutex
	mods  map[string]Manifest
	order []string
	bus   *events.Bus
	ext   *ext.Validator
}

// NewRegistry returns a registry that subscribes modules to bus and declares their ext schemas to v.
func NewRegistry(bus *events.Bus, v *ext.Validator) *Registry {
	return &Registry{mods: map[string]Manifest{}, bus: bus, ext: v}
}

// Register checks a module and wires it. A module must be registered after the modules it depends
// on, which also rules out cycles. Nothing is wired unless every check passes.
func (r *Registry) Register(m Module) error {
	mf := m.Manifest
	r.mu.Lock()
	defer r.mu.Unlock()

	if !keyPattern.MatchString(mf.Key) {
		return fmt.Errorf("modules: key %q must look like fnb.tables", mf.Key)
	}
	if _, dup := r.mods[mf.Key]; dup {
		return fmt.Errorf("modules: %s is already registered", mf.Key)
	}
	if mf.Name == "" || mf.Version < 1 {
		return fmt.Errorf("modules: %s needs a name and a version of 1 or more", mf.Key)
	}
	if mf.TrialDays < 0 {
		return fmt.Errorf("modules: %s: trial_days cannot be negative", mf.Key)
	}
	for _, dep := range mf.DependsOn {
		if _, ok := r.mods[dep]; !ok {
			return fmt.Errorf("modules: %s depends on %s, which must be registered first", mf.Key, dep)
		}
	}
	slots := map[string]bool{}
	for _, s := range Slots {
		slots[s] = true
	}
	for slot := range mf.UISlots {
		if !slots[slot] {
			return fmt.Errorf("modules: %s: %q is not a UI slot (see modules.Slots)", mf.Key, slot)
		}
	}
	subscribes := map[string]bool{}
	for _, t := range mf.Subscribes {
		subscribes[t] = true
	}
	var subs []events.Subscription
	for _, s := range m.Subscriptions {
		for _, t := range s.Types {
			if !subscribes[t] {
				return fmt.Errorf("modules: %s: subscription %s listens to %s, which the manifest does not declare in subscribes", mf.Key, s.Name, t)
			}
		}
		subs = append(subs, events.Subscription{Name: mf.Key + "/" + s.Name, Module: mf.Key, Types: s.Types, Handle: s.Handle})
	}

	// Dry run on a scratch bus so a bad subscription fails before anything is wired.
	probe := events.NewBus()
	for _, s := range subs {
		if err := probe.Subscribe(s); err != nil {
			return err
		}
	}
	if err := r.ext.Declare(mf.Key, mf.Ext); err != nil {
		return err
	}
	for _, s := range subs {
		if err := r.bus.Subscribe(s); err != nil {
			return err
		}
	}
	r.mods[mf.Key] = mf
	r.order = append(r.order, mf.Key)
	return nil
}

// Get returns the manifest of a registered module.
func (r *Registry) Get(key string) (Manifest, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.mods[key]
	return m, ok
}

// Keys lists the registered modules in registration order (dependencies first).
func (r *Registry) Keys() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]string(nil), r.order...)
}

// Dependents returns the registered modules that depend on key, sorted.
func (r *Registry) Dependents(key string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []string
	for k, m := range r.mods {
		for _, d := range m.DependsOn {
			if d == key {
				out = append(out, k)
			}
		}
	}
	sort.Strings(out)
	return out
}
