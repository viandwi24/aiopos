package main

import (
	platformapi "pos/api/internal/core/platform/api"
	coresync "pos/api/internal/core/sync"
	"pos/api/internal/modules/fnbqrorder"
	qrapi "pos/api/internal/modules/fnbqrorder/api"
)

// registerQrOrderSync lets devices pull the QR requests that wait for the cashier and push the decision
// (MOD-04). The entity is served to every device; whether the module is on decides what the app shows,
// and the mutation is refused while the module is off.
func registerQrOrderSync(s *coresync.Service, switches platformapi.Modules) {
	s.RegisterEntity(qrapi.EntityOrder, fnbqrorder.OrderReader())
	s.Register(qrapi.MutationResolve, fnbqrorder.ResolveHandler(switches))
}
