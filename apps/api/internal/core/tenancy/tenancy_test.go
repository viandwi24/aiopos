package tenancy

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"pos/api/internal/core/tenancy/api"
	"pos/api/internal/platform/apperr"
)

func TestPresetFollowsTheBusinessType(t *testing.T) {
	for _, c := range []struct{ kind, want string }{
		{"fnb", "fnb"}, {"retail", "retail"}, {"service", "service"}, {"other", "other"}, {"", "other"}, {"spaceship", "other"},
	} {
		if got := api.PresetFor(c.kind); string(got) != c.want {
			t.Errorf("PresetFor(%q) = %q, want %q", c.kind, got, c.want)
		}
	}
	if api.Preset("FNB").Valid() || api.Preset("").Valid() {
		t.Error("a preset is the exact lower-case key")
	}
}

func TestZone(t *testing.T) {
	for _, ok := range []string{"", "Asia/Jakarta", "Asia/Makassar", "Asia/Jayapura", "UTC", " Asia/Jakarta "} {
		if _, good := zone(ok); !good {
			t.Errorf("zone(%q) refused", ok)
		}
	}
	if got, _ := zone(""); got != api.DefaultTimezone {
		t.Errorf("empty zone = %q, want %q", got, api.DefaultTimezone)
	}
	for _, bad := range []string{"Local", "local", "Mars/Olympus", "../etc/passwd", "WIB"} {
		if _, good := zone(bad); good {
			t.Errorf("zone(%q) accepted", bad)
		}
	}
}

func TestOutletValidation(t *testing.T) {
	ok := api.OutletInput{ID: uuid.New(), Name: "Pusat", Code: "KMG"}
	if _, bad := validateOutlet(apperr.ErrValidation, ok, ""); bad {
		t.Fatal("a good outlet was refused")
	}
	for name, mut := range map[string]func(*api.OutletInput){
		"id":      func(o *api.OutletInput) { o.ID = uuid.Nil },
		"name":    func(o *api.OutletInput) { o.Name = "  " },
		"code":    func(o *api.OutletInput) { o.Code = "kmg" },
		"address": func(o *api.OutletInput) { o.Address = strings.Repeat("a", api.MaxAddressLen+1) },
		"phone":   func(o *api.OutletInput) { o.Phone = strings.Repeat("1", api.MaxPhoneLen+1) },
	} {
		o := ok
		mut(&o)
		e, bad := validateOutlet(apperr.ErrValidation, o, "outlet.")
		if !bad || len(e.Fields()) != 1 || e.Fields()[0].Field != "outlet."+name {
			t.Errorf("%s: fields = %v", name, e.Fields())
		}
	}
	for _, code := range []string{"A", "ABCDEF", "A1", "ab", "KM G", ""} {
		o := ok
		o.Code = code
		if _, bad := validateOutlet(apperr.ErrValidation, o, ""); !bad {
			t.Errorf("code %q accepted", code)
		}
	}
	for _, code := range []string{"AB", "ABC", "ABCDE"} {
		o := ok
		o.Code = code
		if _, bad := validateOutlet(apperr.ErrValidation, o, ""); bad {
			t.Errorf("code %q refused", code)
		}
	}
}

func TestFirstOutletIsFilledWhenTheSignUpSentNone(t *testing.T) {
	id := uuid.New()
	got := firstOutlet(api.OutletInput{}, "Kopi Senja", func() uuid.UUID { return id })
	if got.ID != id || got.Name != "Kopi Senja" || got.Code != "KS" {
		t.Fatalf("first outlet = %+v", got)
	}
	// What an old client sent is kept as it is.
	kept := firstOutlet(api.OutletInput{ID: uuid.New(), Name: "Pusat", Code: "PST"}, "Kopi Senja", func() uuid.UUID { return id })
	if kept.ID == id || kept.Name != "Pusat" || kept.Code != "PST" {
		t.Fatalf("a full outlet was changed: %+v", kept)
	}
	long := firstOutlet(api.OutletInput{}, strings.Repeat("a", 120), uuid.New)
	if n := len([]rune(long.Name)); n > api.MaxOutletName {
		t.Fatalf("outlet name has %d letters", n)
	}
	if got := firstOutlet(api.OutletInput{}, "   ", uuid.New); got.Name != "Outlet utama" || got.Code != "OU" {
		t.Fatalf("blank business name gave %+v", got)
	}
}

func TestSuggestOutletCodeAlwaysPassesTheCodeRule(t *testing.T) {
	for _, name := range []string{"Kopi Senja", "Kemang", "Warung 99", "X", "123", "A B C D E F G", "Toko Bu Wati", "ñandú", ""} {
		if c := suggestOutletCode(name); !outletCode.MatchString(c) {
			t.Errorf("suggestOutletCode(%q) = %q breaks the outlet code rule", name, c)
		}
	}
	if suggestOutletCode("Kemang") != "KMN" || suggestOutletCode("Kemang Raya") != "KR" {
		t.Error("the guess no longer matches the web form")
	}
}

func TestPresetDefaults(t *testing.T) {
	if d := api.PresetDefaultsFor(api.PresetFnb); !d.OrderTypesEnabled || !d.RequireShift {
		t.Errorf("fnb = %+v", d)
	}
	for _, p := range []api.Preset{api.PresetRetail, api.PresetService, api.PresetOther} {
		if d := api.PresetDefaultsFor(p); d.OrderTypesEnabled || d.RequireShift {
			t.Errorf("%s = %+v", p, d)
		}
	}
}
