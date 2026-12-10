package main

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/config"
)

// Names of the environment values the seeder reads (docs/qa/seed-spec.md section 2). Values are
// given by the host (Dokploy in staging, .env in dev), never written in the repository, and never
// printed: errors name the variable and the rule, not what was found in it.
const (
	EnvAccountPassword = "SEED_ACCOUNT_PASSWORD"     // password of every admin account (Rani, Budi, Tono)
	EnvPINOwner        = "SEED_PIN_OWNER"            // six digits
	EnvPINManager      = "SEED_PIN_MANAGER"          // six digits
	EnvPINSupervisor   = "SEED_PIN_SUPERVISOR"       // six digits
	EnvPINCashier      = "SEED_PIN_CASHIER"          // four to six digits (Dewi, Gita)
	EnvPINCashier2     = "SEED_PIN_CASHIER2"         // four to six digits (Eko, Hana)
	EnvPINInactive     = "SEED_PIN_CASHIER_INACTIVE" // optional: the disabled cashier Fitri
	EnvDeviceToken     = "SEED_DEVICE_TOKEN"         // optional: token of the paired demo tablet
)

// Secrets are the values the seed needs. Its String and GoString never show them, so a stray
// %v in a log line cannot leak one.
type Secrets struct {
	AccountPassword string
	pins            map[pinKind]string
	DeviceToken     string
}

func (Secrets) String() string   { return "seed.Secrets{redacted}" }
func (Secrets) GoString() string { return "seed.Secrets{redacted}" }

// PIN returns the PIN for a kind ("" when it was not given).
func (s Secrets) PIN(k pinKind) string { return s.pins[k] }

var pinVars = map[pinKind]string{
	pinOwner: EnvPINOwner, pinManager: EnvPINManager, pinSupervisor: EnvPINSupervisor,
	pinCashier: EnvPINCashier, pinCashier2: EnvPINCashier2, pinInactive: EnvPINInactive,
}

// pinLen is the allowed length per kind (auth-and-roles.md section 3: owner, manager and
// supervisor have six digits, a cashier four to six).
func pinLen(k pinKind) (min, max int) {
	switch k {
	case pinCashier, pinCashier2, pinInactive:
		return 4, 6
	}
	return 6, 6
}

// minDeviceTokenLen: the prefix plus 32 random bytes in base64 is 47 characters; shorter is a typo.
const minDeviceTokenLen = 40

// LoadSecrets reads and validates every value, reporting all problems together.
func LoadSecrets(getenv func(string) string) (Secrets, error) {
	get := func(k string) string { return strings.TrimSpace(getenv(k)) }
	var errs []error
	s := Secrets{pins: map[pinKind]string{}}

	s.AccountPassword = getenv(EnvAccountPassword) // spaces count in a password
	switch n := utf8.RuneCountInString(s.AccountPassword); {
	case s.AccountPassword == "":
		errs = append(errs, fmt.Errorf("%s is required", EnvAccountPassword))
	case n < auth.MinPasswordRunes || len(s.AccountPassword) > auth.MaxPasswordBytes:
		errs = append(errs, fmt.Errorf("%s must be %d to %d characters", EnvAccountPassword, auth.MinPasswordRunes, auth.MaxPasswordBytes))
	}

	seen := map[string]string{}
	for k := pinOwner; k <= pinInactive; k++ {
		name := pinVars[k]
		v := get(name)
		if v == "" {
			if k != pinInactive {
				errs = append(errs, fmt.Errorf("%s is required", name))
			}
			continue
		}
		lo, hi := pinLen(k)
		if len(v) < lo || len(v) > hi || strings.Trim(v, "0123456789") != "" {
			if lo == hi {
				errs = append(errs, fmt.Errorf("%s must be exactly %d digits", name, lo))
			} else {
				errs = append(errs, fmt.Errorf("%s must be %d to %d digits", name, lo, hi))
			}
			continue
		}
		// A PIN is unique inside a business (CORE-05 rule 3) and all businesses use the same set.
		if other, dup := seen[v]; dup {
			errs = append(errs, fmt.Errorf("%s and %s must differ", name, other))
			continue
		}
		seen[v] = name
		s.pins[k] = v
	}

	if t := get(EnvDeviceToken); t != "" {
		if !auth.IsDeviceToken(t) || len(t) < minDeviceTokenLen {
			errs = append(errs, fmt.Errorf("%s is not a device token (it starts with its prefix and has 47 characters)", EnvDeviceToken))
		} else {
			s.DeviceToken = t
		}
	}
	return s, errors.Join(errs...)
}

// CheckEnvironment refuses to run anywhere but local development and staging: the seed deletes and
// recreates its own businesses and must never be pointed at production by accident.
func CheckEnvironment(appEnv string) error {
	switch e := strings.ToLower(strings.TrimSpace(appEnv)); e {
	case "", config.EnvDev, config.EnvStaging:
		return nil
	case config.EnvProduction:
		return errors.New("seed refuses to run when APP_ENV=production")
	default:
		return fmt.Errorf("seed runs only with APP_ENV=%s or %s, got %q", config.EnvDev, config.EnvStaging, e)
	}
}
