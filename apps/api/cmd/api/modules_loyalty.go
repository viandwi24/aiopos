package main

import (
	platformapi "pos/api/internal/core/platform/api"
	coresync "pos/api/internal/core/sync"
	"pos/api/internal/modules/loyalty"
	loyaltyapi "pos/api/internal/modules/loyalty/api"
)

// registerLoyaltySync lets devices pull the program, promos and point balances and push point
// redemptions (MOD-05). The entities are served to every device; whether the module is on decides
// what the app shows, and loyalty.redeem is rejected while the module is off.
func registerLoyaltySync(s *coresync.Service, switches platformapi.Modules) {
	s.RegisterEntity(loyaltyapi.EntityProgram, loyalty.ProgramReader())
	s.RegisterEntity(loyaltyapi.EntityPromo, loyalty.PromoReader())
	s.RegisterEntity(loyaltyapi.EntityBalance, loyalty.BalanceReader())
	s.Register(loyaltyapi.MutationRedeem, loyalty.Redeem(switches))
	// The core checks every "modul:" discount with the module that owns it; without this a promo or points
	// discount is an ordinary one (limit and approval apply).
	loyalty.RegisterVerifiers(switches)
}
