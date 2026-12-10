package platform

import (
	"testing"

	"pos/api/internal/core/platform/api"
)

func TestClampCounts(t *testing.T) {
	cases := []struct {
		name          string
		in            api.SetupCounts
		ok, bad, mods int
	}{
		{"no total only caps", api.SetupCounts{ItemsOK: 5, ItemsFailed: 2, ModulesEnabled: 1}, 5, 2, 1},
		{"clamped to plan size", api.SetupCounts{ItemsOK: 90, ItemsFailed: 50, ModulesEnabled: 70, Total: 10}, 10, 0, 10},
		{"within plan", api.SetupCounts{ItemsOK: 6, ItemsFailed: 3, ModulesEnabled: 2, Total: 10}, 6, 3, 2},
	}
	for _, c := range cases {
		ok, bad, mods := clampCounts(c.in)
		if ok != c.ok || bad != c.bad || mods != c.mods {
			t.Errorf("%s: got %d %d %d", c.name, ok, bad, mods)
		}
	}
}
