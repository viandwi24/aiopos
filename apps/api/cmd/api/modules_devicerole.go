package main

import (
	"pos/api/internal/core/devices"
	platformapi "pos/api/internal/core/platform/api"
	coresync "pos/api/internal/core/sync"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/fnbqrorder"
)

// registerDeviceRolesSync lets a kiosk push its orders and a cashier update the queue screen (PKG-02,
// docs/specs/device-roles.md). Which device may push which type is decided in core/sync (api.Device.AllowedMutation),
// not here. The kiosk order lands in the inbox of fnb.qr_order, so that module must be on (the handler refuses while off).
func registerDeviceRolesSync(s *coresync.Service, switches platformapi.Modules) {
	s.Register(syncapi.MutationKioskOrderSubmit, fnbqrorder.KioskSubmitHandler(switches))
	s.Register(syncapi.MutationQueueUpdate, devices.QueueUpdate())
}
