// Package attendance is the module staff.attendance (MOD-08, docs/specs/modules/staff-attendance.md): shift
// schedules, clock in and out from the cashier with the staff PIN (offline, through one mutation), late and
// early flags against the schedule, manager corrections as new rows, and a recap for payroll. It owns the
// tables staff_attendance_* and changes no core table. It computes no wage and no tax.
package attendance

import (
	"pos/api/internal/modules/attendance/api"
	"pos/api/internal/platform/modules"
)

// Module is what main registers (cmd/api/modules.go). It reacts to no event: a clock row comes from a
// device mutation, never from a sale.
func Module() modules.Module {
	return modules.Module{
		Manifest: modules.Manifest{
			Key:         api.Key,
			Name:        "Absensi dan jadwal",
			Version:     1,
			Permissions: []string{"attendance.manage"},
			UISlots: map[string]string{
				"cashier.nav": "AttendanceNavItem",
				"admin.nav":   "AttendanceAdminNav",
			},
		},
	}
}
