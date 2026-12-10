//go:build integration

package main

// PAR-23: the member card. A QR carries a random token; the server keeps only its hash and a tablet
// downloads the hash with the customer to match a scan offline.

import (
	"context"
	"errors"
	"strings"
	"testing"

	"pos/api/internal/core/customers"
	customersapi "pos/api/internal/core/customers/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

func TestMemberCardIssueAndSync(t *testing.T) {
	k := newKasbonWorld(t)
	registerSyncEntities(k.svc)
	ctx := context.Background()
	svc := customers.New(tenant.New(k.d.App))
	owner := customersapi.Actor{MembershipID: k.owner, Perms: auth.Effective(auth.RoleOwner, nil, nil), Scope: auth.ScopeAll()}

	first, err := svc.IssueMemberCard(ctx, k.a.biz, k.customer, owner)
	if err != nil {
		t.Fatal(err)
	}
	if first.CustomerID != k.customer || len(first.Token) < 20 || first.QRText != customersapi.MemberCardPrefix+first.Token {
		t.Fatalf("card %+v", first)
	}
	if strings.ContainsAny(first.Token, "0123456789") && strings.HasPrefix(first.Token, "08") {
		t.Fatalf("token looks like a phone number: %s", first.Token)
	}
	// Only the hash is stored.
	stored := func() (hash string, at any) {
		var h *string
		if err := k.d.Owner.QueryRow(ctx, `select member_token_hash, member_token_set_at from customers where id = $1`, k.customer).Scan(&h, &at); err != nil || h == nil {
			t.Fatalf("stored hash: %v %v", h, err)
		}
		return *h, at
	}
	h1, _ := stored()
	if h1 != customers.MemberTokenHash(first.Token) || h1 == first.Token || strings.Contains(h1, first.Token) {
		t.Fatalf("stored %q for token %q", h1, first.Token)
	}
	// The tablet downloads the hash with the customer.
	var seen string
	for _, c := range bootstrapAll(t, k.svc, k.a.dev()) {
		if c.Entity != customersapi.EntityCustomer {
			continue
		}
		var dc customers.DeviceCustomer
		strict(t, c.Data, &dc)
		if dc.ID == k.customer && dc.MemberHash != nil {
			seen = *dc.MemberHash
		}
	}
	if seen != h1 {
		t.Fatalf("device hash %q want %q", seen, h1)
	}
	// Issuing again replaces the hash: the printed card no longer matches.
	second, err := svc.IssueMemberCard(ctx, k.a.biz, k.customer, owner)
	if err != nil {
		t.Fatal(err)
	}
	h2, _ := stored()
	if second.Token == first.Token || h2 == h1 || h2 != customers.MemberTokenHash(second.Token) {
		t.Fatalf("replace: %q -> %q", h1, h2)
	}
	d, err := svc.GetCustomer(ctx, k.a.biz, k.customer, owner)
	if err != nil || d.MemberCardAt == nil {
		t.Fatalf("detail %+v %v", d.Customer, err)
	}
	// The audit entry never holds the token.
	var leaked int
	if err := k.d.Owner.QueryRow(ctx, `select count(*) from audit_log where business_id = $1 and action = 'customer.member_card_issued' and data::text like '%' || $2 || '%'`, k.a.biz, second.Token).Scan(&leaked); err != nil || leaked != 0 {
		t.Fatalf("token in audit: %d %v", leaked, err)
	}
	// Another business cannot issue a card for this customer; an archived customer gets none.
	var ae *apperr.Error
	if _, err := svc.IssueMemberCard(ctx, k.b.biz, k.customer, owner); !errors.As(err, &ae) || ae.Code() != "customer_not_found" {
		t.Fatalf("other business: %v", err)
	}
	if _, err := svc.ArchiveCustomer(ctx, k.a.biz, k.customer, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.IssueMemberCard(ctx, k.a.biz, k.customer, owner); err == nil {
		t.Fatal("archived customer got a card")
	}
}
