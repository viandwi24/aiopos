package main

import (
	platformapi "pos/api/internal/core/platform/api"
	coresync "pos/api/internal/core/sync"
	"pos/api/internal/modules/imei"
	imeiapi "pos/api/internal/modules/imei/api"
)

// registerImeiSync lets devices pull the serialized variants and the sellable units of their outlet, and push the
// serials of each sold line (PAR-20). retail.imei.lines is rejected while the module is off.
func registerImeiSync(s *coresync.Service, switches platformapi.Modules) {
	s.RegisterEntity(imeiapi.EntityVariant, imei.VariantReader())
	s.RegisterEntity(imeiapi.EntityUnit, imei.UnitReader())
	s.Register(imeiapi.MutationLines, imei.Lines(switches))
}
