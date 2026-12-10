package main

import (
	platformapi "pos/api/internal/core/platform/api"
	coresync "pos/api/internal/core/sync"
	"pos/api/internal/modules/attendance"
	attendanceapi "pos/api/internal/modules/attendance/api"
)

// registerAttendanceSync lets devices pull who is clocked in and the attendance settings, and push a clock
// event (MOD-08). The entities are served to every device; whether the module is on decides what the app
// shows, and the mutation is refused while the module is off.
func registerAttendanceSync(s *coresync.Service, switches platformapi.Modules, business platformapi.Business) {
	s.RegisterEntity(attendanceapi.EntitySettings, attendance.SettingsReader())
	s.RegisterEntity(attendanceapi.EntityStatus, attendance.StatusReader(business))
	s.Register(attendanceapi.MutationClock, attendance.NewHandlers(switches).Clock())
}
