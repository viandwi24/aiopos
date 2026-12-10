package bundles_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/modules/bundles"
	"pos/api/internal/modules/bundles/api"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/ext"
	"pos/api/internal/platform/modules"
)

// noStock stands in for the stock side: modules may only use core/stock/api.
type noStock struct{}

func (noStock) RecordBundleStock(context.Context, pgx.Tx, uuid.UUID, stockapi.BundleStock) error {
	return nil
}

// The manifest is checked by the registry the way main registers it: key and one subscription for both sales events.
func TestModuleRegisters(t *testing.T) {
	bus := events.NewBus()
	reg := modules.NewRegistry(bus, ext.NewValidator())
	if err := reg.Register(bundles.Module(noStock{})); err != nil {
		t.Fatal(err)
	}
	mf, ok := reg.Get(api.Key)
	if !ok || mf.Name != "Paket" {
		t.Fatalf("manifest: %+v %v", mf, ok)
	}
	for _, typ := range []string{"order.paid", "refund.created"} {
		if got := bus.For(typ); len(got) != 1 || got[0].Module != api.Key {
			t.Errorf("%s subscribers: %+v", typ, got)
		}
	}
}

// What a component takes is its quantity per bundle times the bundles sold, in thousandths: whole numbers, so a
// refund of part of a line returns exactly its share.
func TestComponentMilli(t *testing.T) {
	for _, tc := range []struct {
		per   int32
		sold  int64
		taken int64
	}{
		{2, 1000, 2000}, // 1 Paket Hemat of 2 kopi
		{1, 2000, 2000}, // 2 bundles of 1 roti
		{3, 500, 1500},  // half a bundle (sold by weight or half portion)
		{1000, 1, 1000}, // a thousandth of a bundle of 1000
	} {
		if got := bundles.ComponentMilli(tc.per, tc.sold); got != tc.taken {
			t.Errorf("ComponentMilli(%d, %d) = %d, want %d", tc.per, tc.sold, got, tc.taken)
		}
	}
}

func TestAvailableIsTheLowestTrackedComponent(t *testing.T) {
	comp := func(qty int32, track bool, onHand string) api.Component {
		return api.Component{Qty: qty, TrackStock: track, OnHand: onHand}
	}
	one := func(n int64) *int64 { return &n }
	for _, tc := range []struct {
		name string
		in   []api.Component
		want *int64
	}{
		{"nothing tracked", []api.Component{comp(2, false, "")}, nil},
		{"lowest wins", []api.Component{comp(2, true, "9"), comp(1, true, "7.500")}, one(4)},
		{"untracked is ignored", []api.Component{comp(1, false, ""), comp(3, true, "10")}, one(3)},
		{"negative stock makes none", []api.Component{comp(1, true, "-0.002"), comp(1, true, "50")}, one(0)},
		{"less than one", []api.Component{comp(2, true, "1.999")}, one(0)},
	} {
		got := bundles.Available(tc.in)
		if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
