package main

import (
	platformapi "pos/api/internal/core/platform/api"
	coresync "pos/api/internal/core/sync"
	"pos/api/internal/modules/fnbtables"
	tablesapi "pos/api/internal/modules/fnbtables/api"
)

// registerTablesSync lets devices pull the floor plan and push which tables a bill sits on (MOD-01).
// The entity is served to every device; whether the module is on decides what the app shows, and the
// mutation is refused while the module is off.
func registerTablesSync(s *coresync.Service, switches platformapi.Modules) {
	s.RegisterEntity(tablesapi.EntityTable, fnbtables.TableReader())
	s.Register(tablesapi.MutationSet, fnbtables.SetHandler(switches))
}
