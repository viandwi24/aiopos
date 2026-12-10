package main

import (
	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/core/stock"
	coresync "pos/api/internal/core/sync"
	"pos/api/internal/modules/units"
	unitsapi "pos/api/internal/modules/units/api"
)

// registerUnitsSync lets devices pull the units of variants and push the unit of each sold line (PAR-06). The entity
// is served to every device; whether the module is on decides what the app shows, and retail.units.lines is
// rejected while the module is off.
func registerUnitsSync(s *coresync.Service, switches platformapi.Modules) {
	s.RegisterEntity(unitsapi.EntityVariantUnits, units.VariantReader())
	s.Register(unitsapi.MutationLines, units.Lines(switches, stock.Units{}))
}
