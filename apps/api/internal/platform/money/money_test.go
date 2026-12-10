package money

import (
	"encoding/json"
	"errors"
	"math"
	"testing"
)

func TestAddSubOverflow(t *testing.T) {
	if v, err := IDR(100).Add(250); err != nil || v != 350 {
		t.Fatalf("add: %v %v", v, err)
	}
	if _, err := IDR(math.MaxInt64).Add(1); !errors.Is(err, ErrOverflow) {
		t.Fatalf("add overflow: %v", err)
	}
	if _, err := IDR(math.MinInt64).Add(-1); !errors.Is(err, ErrOverflow) {
		t.Fatalf("add underflow: %v", err)
	}
	if v, err := IDR(100).Sub(250); err != nil || v != -150 {
		t.Fatalf("sub: %v %v", v, err)
	}
	if _, err := IDR(math.MinInt64).Sub(1); !errors.Is(err, ErrOverflow) {
		t.Fatalf("sub underflow: %v", err)
	}
	if _, err := IDR(math.MaxInt64).Sub(-1); !errors.Is(err, ErrOverflow) {
		t.Fatalf("sub overflow: %v", err)
	}
}

func TestMulInt(t *testing.T) {
	cases := []struct {
		a    IDR
		n    int64
		want IDR
		err  bool
	}{
		{15000, 3, 45000, false},
		{0, math.MaxInt64, 0, false},
		{5, 0, 0, false},
		{-500, 2, -1000, false},
		{math.MaxInt64, 2, 0, true},
		{math.MinInt64, -1, 0, true},
		{-1, math.MinInt64, 0, true},
		{1 << 62, 2, 0, true},
	}
	for _, c := range cases {
		got, err := c.a.MulInt(c.n)
		if (err != nil) != c.err || (!c.err && got != c.want) {
			t.Errorf("%d*%d = %d, %v (want %d err=%v)", c.a, c.n, got, err, c.want, c.err)
		}
	}
}

func TestSum(t *testing.T) {
	if v, err := Sum(1000, 2500, 500); err != nil || v != 4000 {
		t.Fatalf("sum: %v %v", v, err)
	}
	if _, err := Sum(math.MaxInt64, 1); !errors.Is(err, ErrOverflow) {
		t.Fatalf("sum overflow: %v", err)
	}
	if v, err := Sum(); err != nil || v != 0 {
		t.Fatalf("empty sum: %v %v", v, err)
	}
}

func TestString(t *testing.T) {
	for in, want := range map[IDR]string{
		0:                "Rp 0",
		999:              "Rp 999",
		1000:             "Rp 1.000",
		1234567:          "Rp 1.234.567",
		-500:             "-Rp 500",
		math.MinInt64:    "-Rp 9.223.372.036.854.775.808",
		math.MaxInt64:    "Rp 9.223.372.036.854.775.807",
		IDR(100_000_000): "Rp 100.000.000",
	} {
		if got := in.String(); got != want {
			t.Errorf("%d: got %q want %q", int64(in), got, want)
		}
	}
}

func TestJSON(t *testing.T) {
	b, err := json.Marshal(struct {
		Total IDR `json:"total"`
	}{79920})
	if err != nil || string(b) != `{"total":79920}` {
		t.Fatalf("marshal: %s %v", b, err)
	}
	var out struct {
		Total IDR `json:"total"`
	}
	if err := json.Unmarshal([]byte(`{"total":79920}`), &out); err != nil || out.Total != 79920 {
		t.Fatalf("unmarshal: %+v %v", out, err)
	}
	for _, bad := range []string{`{"total":79920.5}`, `{"total":"79920"}`, `{"total":1e3}`, `{"total":null}`, `{"total":true}`} {
		var o struct {
			Total IDR `json:"total"`
		}
		if err := json.Unmarshal([]byte(bad), &o); err == nil {
			t.Errorf("%s must be rejected, got %d", bad, o.Total)
		}
	}
}

func TestMinMaxValid(t *testing.T) {
	if Min(3, 5) != 3 || Max(3, 5) != 5 || !IDR(0).Valid() || IDR(-1).Valid() || !IDR(0).IsZero() {
		t.Fatal("min/max/valid")
	}
}
