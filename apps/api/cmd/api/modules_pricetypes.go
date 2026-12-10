package main

import (
	platformapi "pos/api/internal/core/platform/api"
	coresync "pos/api/internal/core/sync"
	"pos/api/internal/modules/pricetypes"
	ptapi "pos/api/internal/modules/pricetypes/api"
)

// registerPriceTypesSync lets devices pull the types, their prices and the type of each customer, and push the
// tag of a sale (PAR-07). The entities are served to every device; whether the module is on decides what the app
// shows, and the tag is rejected while the module is off.
func registerPriceTypesSync(s *coresync.Service, switches platformapi.Modules) {
	s.RegisterEntity(ptapi.EntityType, pricetypes.TypeReader())
	s.RegisterEntity(ptapi.EntityPrice, pricetypes.PriceReader())
	s.RegisterEntity(ptapi.EntityCustomer, pricetypes.CustomerReader())
	s.Register(ptapi.MutationTag, pricetypes.Tag(switches))
}
