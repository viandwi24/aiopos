//go:build integration

package main

// GET /v1/stream and the open-bill hold over HTTP, as a paired tablet calls them (US-144, CORE-14).

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/sales"
	coresync "pos/api/internal/core/sync"
	apihttp "pos/api/internal/http"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/stream"
	"pos/api/internal/platform/tenant"
)

func TestStreamOverHTTP(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := dbtest.New(t)
	biz := uuid.New()
	cat, err := dbtest.LoadCatalog(ctx, d.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := dbtest.NewGenerator(cat, nil).Seed(ctx, d.Owner, biz); err != nil {
		t.Fatal(err)
	}
	tok, hash := auth.NewDeviceToken()
	var outlet uuid.UUID
	if err := d.Owner.QueryRow(ctx, `update devices set token_hash = $2 where business_id = $1 returning outlet_id`, biz, hash).Scan(&outlet); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc, err := auth.New(tenant.New(d.App), &auth.CaptureSender{}, nil, auth.Config{Secret: []byte(strings.Repeat("s", 32)), Argon: auth.TestArgon})
	if err != nil {
		t.Fatal(err)
	}
	hub := stream.NewHub(log)
	ready := make(chan struct{})
	go hub.Listen(ctx, func(ctx context.Context) (*pgx.Conn, error) { return pgx.Connect(ctx, d.URL) }, ready)
	<-ready
	srv := httptest.NewServer(apihttp.New(apihttp.Deps{
		Log: log, Auth: svc, Sync: coresync.New(tenant.New(d.App), nil), Stream: hub,
		OpenOrders: sales.NewOpenOrders(tenant.New(d.App)),
	}))
	defer srv.Close()

	get := func(path, token string) *http.Response {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("X-Business-Id", biz.String())
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := get("/v1/stream", ""); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("stream without a token: %d", res.StatusCode)
	}
	res := get("/v1/stream", tok)
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("stream: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	events := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(res.Body)
		var ev string
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				ev = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				events <- ev + " " + strings.TrimPrefix(line, "data: ")
			}
		}
		close(events)
	}()
	next := func() string {
		select {
		case e := <-events:
			return e
		case <-time.After(10 * time.Second):
			t.Fatal("no event within 10s")
		}
		return ""
	}
	if e := next(); !strings.HasPrefix(e, "ready ") {
		t.Fatalf("first event %q", e)
	}
	for hub.Subscribers() == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := d.Owner.Exec(ctx, `insert into change_log (business_id, outlet_id, entity, entity_id, op) values ($1, $2, 'open_order', $3, 'upsert')`, biz, outlet, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if e := next(); e != `change {"entity":"open_order"}` && e != `change {"entity" : "open_order"}` {
		t.Fatalf("change event %q", e)
	}
	// The hold of a bill that does not exist (or is not open) is 404.
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/open-orders/"+uuid.NewString()+"/claim", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("X-Business-Id", biz.String())
	if r, err := http.DefaultClient.Do(req); err != nil || r.StatusCode != http.StatusNotFound {
		t.Fatalf("claim of an unknown bill: %v %v", r.StatusCode, err)
	}

	// Shutdown (cmd/api main): the open stream says bye "shutdown" and returns, so the server stops
	// at once instead of waiting for its timeout; a new stream is refused meanwhile.
	hub.CloseAll(stream.ByeShutdown)
	if e := next(); e != `bye {"reason":"shutdown"}` {
		t.Fatalf("shutdown event %q", e)
	}
	if r := get("/v1/stream", tok); r.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("stream while shutting down: %d", r.StatusCode)
	}
	// The client may hold a spare connection it dialled but never used (a dial race); the server counts
	// such a new connection as busy for 5 s, so drop the client's idle ones first.
	http.DefaultClient.CloseIdleConnections()
	shutCtx, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	if err := srv.Config.Shutdown(shutCtx); err != nil {
		t.Fatalf("shutdown with streams ended: %v", err)
	}
}
