//go:build integration

package http_test

import (
	"context"
	"fmt"
	"testing"

	apihttp "pos/api/internal/http"
	"pos/api/internal/platform/db"
	"pos/api/internal/platform/dbtest"
)

func TestServerOnRealDatabase(t *testing.T) {
	d := dbtest.New(t)
	dir, err := db.FindMigrationsDir(".")
	if err != nil {
		t.Fatal(err)
	}
	api := &productsAPI{}
	s := newServer(t, apihttp.Deps{
		API:         api,
		Idempotency: &db.IdempotencyStore{Pool: d.App},
		Ready: func(ctx context.Context) error {
			n, err := db.Pending(ctx, d.App, dir)
			if err != nil {
				return err
			}
			if n > 0 {
				return fmt.Errorf("%d pending", n)
			}
			return nil
		},
	})

	if resp, body := do(t, "GET", s.URL+"/readyz", ""); resp.StatusCode != 200 {
		t.Fatalf("readyz: %d %s", resp.StatusCode, body)
	}

	hdr := []string{"Idempotency-Key", "0197b3a0-0000-7000-8000-000000000001", "X-Business-Id", "0197b3a0-0000-7000-8000-000000000009"}
	r1, b1 := do(t, "POST", s.URL+"/v1/products", `{"name":"Kopi"}`, hdr...)
	r2, b2 := do(t, "POST", s.URL+"/v1/products", `{"name":"Kopi"}`, hdr...)
	if r1.StatusCode != 201 || r2.StatusCode != 201 || string(b1) != string(b2) || api.created.Load() != 1 {
		t.Fatalf("replay via Postgres failed: %d %d %q %q", r1.StatusCode, r2.StatusCode, b1, b2)
	}
	if r2.Header.Get("Idempotent-Replayed") != "true" {
		t.Fatal("replay must be marked")
	}

	// Closing the database makes the instance not ready instead of crashing it.
	d.App.Close()
	if resp, _ := do(t, "GET", s.URL+"/readyz", ""); resp.StatusCode != 503 {
		t.Fatalf("readyz with database down: %d", resp.StatusCode)
	}
}
