package catalog

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/catalog/api"
	"pos/api/internal/core/catalog/store"
)

func TestOptionalDistinguishesAbsentFromNull(t *testing.T) {
	var in struct {
		Cat      api.Optional[*uuid.UUID] `json:"category_id"`
		Name     api.Optional[string]     `json:"name"`
		Archived api.Optional[bool]       `json:"archived"`
	}
	if err := json.Unmarshal([]byte(`{}`), &in); err != nil || in.Cat.Set || in.Name.Set || in.Archived.Set {
		t.Fatalf("absent keys must stay unset: %+v %v", in, err)
	}
	if err := json.Unmarshal([]byte(`{"category_id":null,"archived":null,"name":null}`), &in); err != nil {
		t.Fatal(err)
	}
	if !in.Cat.Set || in.Cat.Value != nil {
		t.Errorf("null on a pointer means clear: %+v", in.Cat)
	}
	if in.Archived.Set || in.Name.Set {
		t.Errorf("null on a plain value must not count as sent: %+v %+v", in.Archived, in.Name)
	}
	id := uuid.New()
	if err := json.Unmarshal([]byte(`{"category_id":"`+id.String()+`","archived":true}`), &in); err != nil {
		t.Fatal(err)
	}
	if in.Cat.Value == nil || *in.Cat.Value != id || !in.Archived.Set || !in.Archived.Value {
		t.Errorf("values: %+v", in)
	}
}

func TestValidation(t *testing.T) {
	if _, err := text("name", "  ", 10, true); err == nil {
		t.Error("blank name accepted")
	}
	if v, err := text("name", "  Es Teh ", 10, true); err != nil || v != "Es Teh" {
		t.Errorf("trim: %q %v", v, err)
	}
	if _, err := text("name", strings.Repeat("a", 11), 10, true); err == nil {
		t.Error("too long accepted")
	}
	if _, err := text("name", "a\x00b", 10, true); err == nil {
		t.Error("control character accepted")
	}
	if err := price("price", -1); err == nil {
		t.Error("negative price accepted")
	}
	if err := price("price", api.MaxPrice+1); err == nil {
		t.Error("absurd price accepted")
	}
	if err := price("price", 0); err != nil {
		t.Errorf("free item refused: %v", err)
	}
	if _, err := kind("food"); err == nil {
		t.Error("unknown kind accepted")
	}
	if got := likePattern(`50%_off\`); got != `50\%\_off\\` {
		t.Errorf("likePattern = %q", got)
	}
}

func TestETagAndIfMatch(t *testing.T) {
	cur := store.Product{UpdatedAt: time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC)}
	tag := api.Product{UpdatedAt: cur.UpdatedAt}.ETag()
	for _, ok := range []string{"", "*", tag, "W/" + tag, " " + tag + " "} {
		if err := checkIfMatch(ok, cur); err != nil {
			t.Errorf("If-Match %q refused: %v", ok, err)
		}
	}
	if err := checkIfMatch(`"zzz"`, cur); err == nil {
		t.Error("stale If-Match accepted")
	}
	later := api.Product{UpdatedAt: cur.UpdatedAt.Add(time.Microsecond)}.ETag()
	if later == tag {
		t.Error("ETag must change with one microsecond")
	}
}

func TestCursorRoundTrip(t *testing.T) {
	c := cursor{N: "es teh", I: uuid.New()}
	got, err := decodeCursor(encodeCursor(c))
	if err != nil || got != c {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	for _, bad := range []string{"%%%", "e30", encodeCursor(cursor{N: "x"})} {
		if _, err := decodeCursor(bad); err == nil {
			t.Errorf("cursor %q accepted", bad)
		}
	}
}

func TestGeneratedSKUShape(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		s, err := randomSKU()
		if err != nil || len(s) != 12 || !strings.HasPrefix(s, "SKU-") || strings.ContainsAny(s[4:], "01OI") {
			t.Fatalf("sku %q %v", s, err)
		}
		seen[s] = true
	}
	if len(seen) < 199 {
		t.Errorf("generated SKUs collide too often: %d distinct of 200", len(seen))
	}
}
