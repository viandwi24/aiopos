package api

// Device roles (PKG-02, docs/specs/device-roles.md). A cashier device is unrestricted (what the MVP always had). The
// other roles are cut down here, in one place, so a display token cannot push a sale or read what a till reads.

// Roles a device can have.
const (
	RoleCashier         = "cashier"
	RoleCustomerDisplay = "customer_display"
	RoleQueueDisplay    = "queue_display"
	RoleKiosk           = "kiosk"
)

// Mutation types of the extra roles (docs/architecture/offline-sync.md).
const (
	// MutationKioskOrderSubmit: a kiosk sends the order of a customer. Lands in the inbox of QR orders.
	MutationKioskOrderSubmit = "kiosk.order.submit"
	// MutationQueueUpdate: the cashier calls an order ("siap diambil") or marks it taken, for the queue screen.
	MutationQueueUpdate = "queue.update"
)

// kioskEntities are what a kiosk pulls: the menu (no cost price: the catalog readers leave it out), the settings of the business and the module switches. Never customers, orders,
// payments, kitchen tickets or other outlets (the readers narrow to the outlet of the device).
var kioskEntities = map[string]bool{
	"category": true, "product": true, "modifier_group": true, "settings": true, "business_module": true,
}

// kioskMutations are the only writes a kiosk may push.
var kioskMutations = map[string]bool{"device.heartbeat": true, MutationKioskOrderSubmit: true}

// IsCashier reports whether the device has the full cashier rights. Fail closed: an empty role is nothing, so a
// builder of Device that forgets the role gets no rights (never staff rows either: the kiosk has its own exit PIN).
func (d Device) IsCashier() bool { return d.Role == RoleCashier }

// AllowedMutation says whether a device of this role may push a mutation of this type.
func (d Device) AllowedMutation(typ string) bool {
	switch {
	case d.IsCashier():
		return typ != MutationKioskOrderSubmit // only a kiosk sends it
	case d.Role == RoleKiosk:
		return kioskMutations[typ]
	}
	return false // the displays push nothing
}

// AllowedEntity says whether a device of this role may pull an entity.
func (d Device) AllowedEntity(entity string) bool {
	switch {
	case d.IsCashier():
		return true
	case d.Role == RoleKiosk:
		return kioskEntities[entity]
	}
	return false
}

// AllowedEntities lists the entities a restricted device may pull, nil for a role without a limit.
func (d Device) AllowedEntities() []string {
	if d.IsCashier() {
		return nil
	}
	out := []string{}
	if d.Role == RoleKiosk {
		for e := range kioskEntities {
			out = append(out, e)
		}
	}
	return out
}
