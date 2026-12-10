// Package fnbtables is the module fnb.tables (MOD-01 Meja): the floor plan per outlet (areas and
// tables), which open bill sits on which table, moving and joining tables. Spec:
// docs/specs/modules/fnb-tables.md.
//
// The module owns three tables (fnb_areas, fnb_tables, fnb_table_bills). A bill's table is a link row
// of the module, never a column or ext of orders: orders are append-only (ADR-0007) and the core does
// not read module data. Devices set tables with the mutation fnb.tables.set and pull the entity
// fnb_table; the events order.paid, order.voided and order.split free the tables of a closed bill.
package fnbtables

import (
	"pos/api/internal/modules/fnbtables/api"
	"pos/api/internal/platform/modules"
)

// Events the module reacts to (core, events.md section 3) and announces (events.md section 4).
const (
	EventPaid    = "order.paid"
	EventVoided  = "order.voided"
	EventSplit   = "order.split"
	EventChanged = "table.status_changed"
)

// Module is what main registers (cmd/api/modules.go).
func Module() modules.Module {
	return modules.Module{
		Manifest: modules.Manifest{
			Key:         api.Key,
			Name:        "Meja",
			Version:     1,
			Permissions: []string{api.PermManage, api.PermMoveOrder},
			Subscribes:  []string{EventPaid, EventVoided, EventSplit},
			Publishes:   []string{EventChanged},
			UISlots: map[string]string{
				"cashier.nav":           "TablesNavItem",
				"cashier.order_header":  "TableBadge",
				"cashier.order_actions": "MoveTableButton",
				"admin.nav":             "TablesAdminNavItem",
			},
		},
		Subscriptions: []modules.Subscription{
			{Name: "release", Types: []string{EventPaid, EventVoided, EventSplit}, Handle: handleClosed},
		},
	}
}
