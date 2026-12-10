package modules_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"pos/api/internal/platform/events"
	"pos/api/internal/platform/ext"
	"pos/api/internal/platform/modules"
)

func newRegistry() (*modules.Registry, *events.Bus, *ext.Validator) {
	b, v := events.NewBus(), ext.NewValidator()
	return modules.NewRegistry(b, v), b, v
}

func tables() modules.Module {
	return modules.Module{
		Manifest: modules.Manifest{
			Key: "fnb.tables", Name: "Meja", Version: 1, TrialDays: 14,
			Ext:        map[string]json.RawMessage{ext.EntityOrder: json.RawMessage(`{"type":"object"}`)},
			Subscribes: []string{"order.saved_open", "order.paid"},
			Publishes:  []string{"table.status_changed"},
			UISlots:    map[string]string{"cashier.order_header": "TableBadge", "cashier.nav": "TablesNavItem"},
		},
		Subscriptions: []modules.Subscription{{
			Name: "occupy", Types: []string{"order.saved_open"},
			Handle: func(context.Context, pgx.Tx, events.Event) error { return nil },
		}},
	}
}

func TestRegisterWiresEverything(t *testing.T) {
	r, bus, v := newRegistry()
	if err := r.Register(tables()); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Get("fnb.tables"); !ok || len(r.Keys()) != 1 {
		t.Fatal("the module is not in the registry")
	}
	subs := bus.For("order.saved_open")
	if len(subs) != 1 || subs[0].Name != "fnb.tables/occupy" || subs[0].Module != "fnb.tables" {
		t.Fatalf("subscription not wired with the module key: %+v", subs)
	}
	err := v.Validate(ext.EntityOrder, json.RawMessage(`{"fnb.tables":{}}`), map[string]bool{"fnb.tables": true})
	if err != nil {
		t.Fatalf("the ext schema was not declared: %v", err)
	}
}

func TestRegisterRefusals(t *testing.T) {
	mutate := func(f func(*modules.Module)) modules.Module { m := tables(); f(&m); return m }
	cases := map[string]modules.Module{
		"bad key":              mutate(func(m *modules.Module) { m.Manifest.Key = "Tables" }),
		"no name":              mutate(func(m *modules.Module) { m.Manifest.Name = "" }),
		"version zero":         mutate(func(m *modules.Module) { m.Manifest.Version = 0 }),
		"negative trial":       mutate(func(m *modules.Module) { m.Manifest.TrialDays = -1 }),
		"unknown dependency":   mutate(func(m *modules.Module) { m.Manifest.DependsOn = []string{"kds.screen"} }),
		"unknown slot":         mutate(func(m *modules.Module) { m.Manifest.UISlots = map[string]string{"cashier.footer": "X"} }),
		"undeclared subscribe": mutate(func(m *modules.Module) { m.Subscriptions[0].Types = []string{"order.voided"} }),
		"bad ext schema": mutate(func(m *modules.Module) {
			m.Manifest.Ext = map[string]json.RawMessage{ext.EntityOrder: json.RawMessage(`{"oneOf":[]}`)}
		}),
		"ext on a customer": mutate(func(m *modules.Module) {
			m.Manifest.Ext = map[string]json.RawMessage{"customer": json.RawMessage(`{}`)}
		}),
	}
	for name, m := range cases {
		t.Run(name, func(t *testing.T) {
			r, bus, _ := newRegistry()
			if err := r.Register(m); err == nil {
				t.Fatal("expected a refusal")
			}
			if len(r.Keys()) != 0 || len(bus.For("order.saved_open")) != 0 {
				t.Fatal("a refused module must leave nothing behind")
			}
		})
	}
	r, _, _ := newRegistry()
	if err := r.Register(tables()); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(tables()); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("a key is registered once: %v", err)
	}
}

func TestDependencies(t *testing.T) {
	r, _, _ := newRegistry()
	if err := r.Register(tables()); err != nil {
		t.Fatal(err)
	}
	kds := modules.Module{Manifest: modules.Manifest{Key: "kds.screen", Name: "Dapur", Version: 1, DependsOn: []string{"fnb.tables"}}}
	if err := r.Register(kds); err != nil {
		t.Fatal(err)
	}
	if got := r.Dependents("fnb.tables"); len(got) != 1 || got[0] != "kds.screen" {
		t.Fatalf("dependents: %v", got)
	}
	if k := r.Keys(); k[0] != "fnb.tables" || k[1] != "kds.screen" {
		t.Fatalf("dependencies come first: %v", k)
	}
}
