//go:build integration

package main

// The digital receipt of a paid bundle lists what the bundle held (PAR-17): "isi: 2× Kopi, 1× Teh" (order by name), from the copy
// taken when the sale was paid, so editing the bundle afterwards changes no receipt.

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"pos/api/internal/core/receipts"
	receiptsapi "pos/api/internal/core/receipts/api"
	"pos/api/internal/modules/bundles"
	"pos/api/internal/modules/bundles/api"
	"pos/api/internal/platform/tenant"
)

func TestBundlesReceiptShowsTheContents(t *testing.T) {
	r := newBundlesRig(t)
	ctx := context.Background()
	if _, err := r.svc.Put(ctx, r.a.biz, r.product, r.hemat(), api.Actor{}); err != nil {
		t.Fatal(err)
	}
	shift := r.open(t, r.cashier, 100000)
	s, _ := r.sellBundles(t, shift)
	r.settle(t)

	token := newReceiptToken()
	want(t, r.pushLink(t, r.a, r.cashier, uuid.New(), linkBody(s.id(), token)), "applied", "")
	svc := receipts.New(tenant.New(r.d.App), 0, nil).WithLineNotes(bundles.ReceiptNotes)
	got, err := svc.Public(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	var bundle, plain *receiptsapi.Line
	for i := range got.Lines {
		if got.Lines[i].Name == "Paket Hemat" {
			bundle = &got.Lines[i]
		} else {
			plain = &got.Lines[i]
		}
	}
	if bundle == nil || len(bundle.Modifiers) != 1 || !strings.HasPrefix(bundle.Modifiers[0], "isi: ") || !strings.Contains(bundle.Modifiers[0], "2× ") || !strings.Contains(bundle.Modifiers[0], "1× ") {
		t.Fatalf("bundle line: %+v", bundle)
	}
	if plain != nil && len(plain.Modifiers) != 0 {
		t.Fatalf("an ordinary line must carry no contents: %+v", plain)
	}
	// Without the provider the receipt is what it always was.
	bare, err := receipts.New(tenant.New(r.d.App), 0, nil).Public(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range bare.Lines {
		if len(l.Modifiers) != 0 {
			t.Fatalf("no provider, yet %+v", l)
		}
	}
}
