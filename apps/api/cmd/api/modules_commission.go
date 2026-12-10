package main

import (
	platformapi "pos/api/internal/core/platform/api"
	coresync "pos/api/internal/core/sync"
	"pos/api/internal/modules/commission"
	commissionapi "pos/api/internal/modules/commission/api"
)

// registerCommissionSync lets devices push the staff member who did each line of a sale (PAR-09). The mutation is
// rejected while the module is off.
func registerCommissionSync(s *coresync.Service, switches platformapi.Modules) {
	s.Register(commissionapi.MutationLines, commission.Lines(switches))
}
