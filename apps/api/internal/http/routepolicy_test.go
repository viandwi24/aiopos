package http

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"pos/api/internal/platform/auth"
)

// The OpenAPI file is the contract; every operation in it must have an access policy, and the
// table must not keep rules for operations that were removed. A new endpoint therefore cannot
// ship without someone deciding who may call it.
func TestEveryOperationHasAnAccessPolicy(t *testing.T) {
	raw, err := os.ReadFile("../../../../docs/architecture/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	pathRe := regexp.MustCompile(`^  (/[^\s:]*):\s*$`)
	methodRe := regexp.MustCompile(`^    (get|post|put|patch|delete):\s*$`)

	ops := map[string]bool{}
	var path string
	inPaths := false
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "paths:") {
			inPaths = true
			continue
		}
		if inPaths && line != "" && line[0] != ' ' && line[0] != '#' {
			inPaths = false
		}
		if !inPaths {
			continue
		}
		if m := pathRe.FindStringSubmatch(line); m != nil {
			path = m[1]
		} else if m := methodRe.FindStringSubmatch(line); m != nil && path != "" {
			ops[strings.ToUpper(m[1])+" /v1"+path] = true
		}
	}
	if len(ops) < 20 {
		t.Fatalf("read only %d operations from openapi.yaml; the scan is broken", len(ops))
	}

	var missing, stale []string
	for op := range ops {
		if _, ok := policies[op]; !ok {
			missing = append(missing, op)
		}
	}
	for op := range policies {
		if !ops[op] {
			stale = append(stale, op)
		}
	}
	sort.Strings(missing)
	sort.Strings(stale)
	if len(missing) > 0 {
		t.Errorf("operations without an access policy (add them to routepolicy.go): %v", missing)
	}
	if len(stale) > 0 {
		t.Errorf("policies for operations that are not in openapi.yaml: %v", stale)
	}
}

func TestPolicyShapes(t *testing.T) {
	for op, p := range policies {
		if p.Who == 0 {
			t.Errorf("%s: nobody may call it", op)
		}
		if p.Who&byAnyone != 0 && (p.Business || len(p.AnyOf) > 0 || p.Sensitive) {
			t.Errorf("%s: a public operation cannot ask for a business, permission or re-entry", op)
		}
		if len(p.AnyOf) > 0 && !p.Business {
			t.Errorf("%s: permissions need a business", op)
		}
		if p.Who&byKey != 0 && (p.Who != byKey || p.Scope == "" || p.Business || len(p.AnyOf) > 0) {
			t.Errorf("%s: a public API route takes an API key and a scope only", op)
		}
		if p.Sensitive && p.Who&byUser == 0 {
			t.Errorf("%s: only accounts can re-enter a password", op)
		}
	}
}

// Every operation that narrows by ?outlet_id must be a member route: the auth middleware checks
// that parameter against the outlet scope of the member (issue #143), and only for member routes.
// A new endpoint with the parameter is covered by the check, but never by being public or
// device-only by mistake.
func TestOutletParamRoutesAreMemberRoutes(t *testing.T) {
	raw, err := os.ReadFile("../../../../docs/architecture/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	pathRe := regexp.MustCompile(`^  (/[^\s:]*):\s*$`)
	methodRe := regexp.MustCompile(`^    (get|post|put|patch|delete):\s*$`)
	paramRe := regexp.MustCompile(`name:\s*outlet_id,\s*in:\s*query`)

	var path, op string
	var withParam []string
	for _, line := range strings.Split(string(raw), "\n") {
		if m := pathRe.FindStringSubmatch(line); m != nil {
			path, op = m[1], ""
		} else if m := methodRe.FindStringSubmatch(line); m != nil && path != "" {
			op = strings.ToUpper(m[1]) + " /v1" + path
		} else if op != "" && paramRe.MatchString(line) {
			withParam = append(withParam, op)
		}
	}
	if len(withParam) < 2 {
		t.Fatalf("found %d operations with an outlet_id query parameter; the scan is broken", len(withParam))
	}
	for _, op := range withParam {
		p, ok := policies[op]
		if ok && p.Who&byKey != 0 {
			continue // an API key sees the whole business: there is no outlet scope to check
		}
		if !ok || p.Who&byUser == 0 || !p.Business || p.Who&byAnyone != 0 {
			t.Errorf("%s takes outlet_id but is not a member route; the outlet scope check would not run", op)
		}
	}
}

// A manager keeps the ready-made discounts (discount.manage) without holding settings.manage; the settings page shows
// that manager the Diskon tab only, so the settings read itself must stay owner-only.
func TestManagerReachesDiscountPresetsButNotSettings(t *testing.T) {
	for _, op := range []string{"GET /v1/discount-presets", "POST /v1/discount-presets", "PATCH /v1/discount-presets/{preset_id}"} {
		p, ok := policies[op]
		if !ok || len(p.AnyOf) != 1 || p.AnyOf[0] != auth.DiscountManage {
			t.Fatalf("%s: want discount.manage only, got %+v", op, p)
		}
	}
	if !auth.RoleHas(auth.RoleManager, auth.DiscountManage) || auth.RoleHas(auth.RoleCashier, auth.DiscountManage) {
		t.Fatal("discount.manage: managers yes, cashiers no")
	}
	if auth.RoleHas(auth.RoleManager, auth.SettingsManage) {
		t.Fatal("settings.manage must stay owner-only")
	}
}
