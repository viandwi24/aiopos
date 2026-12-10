package auth

import "sort"

// Role is a built-in role (auth-and-roles.md section 3).
type Role string

const (
	RoleOwner      Role = "owner"
	RoleManager    Role = "manager"
	RoleSupervisor Role = "supervisor"
	RoleCashier    Role = "cashier"
)

// Valid reports whether r is one of the four built-in roles.
func (r Role) Valid() bool {
	switch r {
	case RoleOwner, RoleManager, RoleSupervisor, RoleCashier:
		return true
	}
	return false
}

// Permission is a named right (auth-and-roles.md section 4). The names are part of the contract
// with the apps and the sync protocol: never rename one.
type Permission string

const (
	OrderCreate          Permission = "order.create"
	OrderDiscount        Permission = "order.discount"
	OrderLineVoid        Permission = "order.line.void"
	OrderVoid            Permission = "order.void"
	OrderRefund          Permission = "order.refund"
	PaymentRemovePending Permission = "payment.remove_pending"
	ReceivableCreate     Permission = "receivable.create"
	ReceivableOverLimit  Permission = "receivable.over_limit"
	ReceivableWriteOff   Permission = "receivable.write_off"
	CashPayIn            Permission = "cash.pay_in"
	CashPayOut           Permission = "cash.pay_out"
	CashDrawerOpen       Permission = "cash.drawer.open"
	ShiftOpenClose       Permission = "shift.open_close"
	ShiftViewExpected    Permission = "shift.view_expected"
	CustomerManage       Permission = "customer.manage"
	CatalogManage        Permission = "catalog.manage"
	StockAdjust          Permission = "stock.adjust"
	// StockTransfer moves stock between outlets (PKG-01, docs/specs/stock.md).
	StockTransfer Permission = "stock.transfer"
	// RecipesManage is the right of the module fnb.recipes (docs/specs/modules/fnb-recipes.md).
	RecipesManage Permission = "recipes.manage"
	// PurchasingManage is the right of the module inventory.purchasing (docs/specs/modules/inventory-purchasing.md).
	PurchasingManage Permission = "purchasing.manage"
	ReportView       Permission = "report.view"
	// ReportViewOwnShift is the "shift sendiri" cell of the supervisor in the report.view row. It is
	// its own name so a check never has to guess which shift is meant.
	ReportViewOwnShift Permission = "report.view_own_shift"
	ReportViewProfit   Permission = "report.view_profit"
	StaffManage        Permission = "staff.manage"
	DeviceManage       Permission = "device.manage"
	SettingsManage     Permission = "settings.manage"
	ModuleManage       Permission = "module.manage"
	// BillingManage: plan, trials, invoices (docs/specs/billing.md). Owner only.
	BillingManage Permission = "billing.manage"
	DataExport    Permission = "data.export"
	AuditView     Permission = "audit.view"
	// Module loyalty.promo (MOD-05): the program, tiers and promos; redeeming points at the till.
	LoyaltyManage Permission = "loyalty.manage"
	LoyaltyRedeem Permission = "loyalty.redeem"
	// LoyaltyPointsBulk imports, resets and switches points of many customers at once (PAR-12).
	LoyaltyPointsBulk Permission = "loyalty.points_bulk"
	// Module fnb.tables (MOD-01).
	TablesManage    Permission = "tables.manage"
	TablesMoveOrder Permission = "tables.move_order"
	// Module sales.online_orders (MOD-06).
	OnlineManage Permission = "online.manage"
	OnlineAccept Permission = "online.accept"
	// Module crm.broadcast (MOD-10).
	BroadcastManage  Permission = "broadcast.manage"
	BroadcastConsent Permission = "broadcast.consent"
	// Module sales.marketplace (MOD-11).
	MarketplaceManage Permission = "marketplace.manage"
	// IntegrationManage: API keys and webhooks for third parties (docs/specs/public-api.md). Owner only.
	IntegrationManage Permission = "integration.manage"
	// Module fnb.kitchen (MOD-02).
	KitchenManage Permission = "kitchen.manage"
	// Module fnb.qr_order (MOD-04): QR and the switch in the admin; accepting a request at the till.
	QrOrderManage  Permission = "qrorder.manage"
	QrOrderConfirm Permission = "qrorder.confirm"
	// QrOrderAvailability is the quick "Habis" switch of a product on the QR menu (PAR-11): every role.
	QrOrderAvailability Permission = "qrorder.availability"
	// Module sales.storefront (PAR-18): the shop, its orders and links in the admin; making the bill of a confirmed online order at the till.
	StorefrontManage Permission = "storefront.manage"
	StorefrontLink   Permission = "storefront.link"
	// PKG-02 (device roles): call an order on the queue screen ("siap diambil") or mark it taken.
	QueueCall Permission = "queue.call"
	// Module staff.attendance (MOD-08): schedules, corrections, settings and the recap.
	AttendanceManage Permission = "attendance.manage"
	// Module finance.accounting (MOD-09): reading the books and reports; editing accounts, manual entries, backfill.
	AccountingView   Permission = "accounting.view"
	AccountingManage Permission = "accounting.manage"
	// FinanceManage records and reverses income and expenses outside a shift (PAR-03, docs/specs/finance.md). Reading them is report.view.
	FinanceManage Permission = "finance.manage"
	// TrainingUse starts "Mode latihan" at the till (docs/specs/training-mode.md). Local only: the server never sees
	// practice data, so no route checks it; it travels to the device in the staff rows.
	TrainingUse Permission = "training.use"
	// DiscountManage keeps the ready-made discounts (PAR-02, docs/specs/sales.md). Giving one at the till is
	// still order.discount with the giver's own limit.
	DiscountManage Permission = "discount.manage"
	// Module staff.commission (PAR-09): groups, rules, members and the commission report.
	CommissionManage Permission = "commission.manage"
	// ReviewManage hides a receipt review from the summary (PAR-10, docs/specs/receipts.md "Ulasan"). Reading is
	// report.view; the on/off switch is settings.manage.
	ReviewManage Permission = "review.manage"
	// PurchasingInvoiceAI uploads a supplier invoice (photo or PDF) to be read, reviews and maps its lines and makes a
	// draft purchase order from it (PAR-22, docs/specs/modules/inventory-purchasing.md "Faktur dari foto"). The
	// purchase order that results is still placed and received with purchasing.manage.
	PurchasingInvoiceAI Permission = "purchasing.invoice_ai"
	// ImeiManage flags serialized variants, receives IMEI and serial numbers and corrects a unit (module retail.imei,
	// PAR-20, docs/specs/modules/retail-imei.md). Choosing serials at the till is order.create.
	ImeiManage Permission = "imei.manage"
)

// matrix is the table of section 4, one line per permission: owner, manager, supervisor, cashier.
// A test reads the markdown table and compares, so the two cannot drift apart.
var matrix = map[Permission][4]bool{
	OrderCreate:          {true, true, true, true},
	OrderDiscount:        {true, true, true, true}, // the cashier's limit (0%) is memberships.discount_limit_bp
	OrderLineVoid:        {true, true, true, false},
	OrderVoid:            {true, true, true, false},
	OrderRefund:          {true, true, true, false},
	PaymentRemovePending: {true, true, true, false},
	ReceivableCreate:     {true, true, true, true},
	ReceivableOverLimit:  {true, true, true, false},
	ReceivableWriteOff:   {true, false, false, false},
	CashPayIn:            {true, true, true, true},
	CashPayOut:           {true, true, true, false},
	CashDrawerOpen:       {true, true, true, false},
	ShiftOpenClose:       {true, true, true, true},
	ShiftViewExpected:    {true, true, false, false},
	CustomerManage:       {true, true, true, true},
	CatalogManage:        {true, true, false, false},
	StockAdjust:          {true, true, true, false},
	StockTransfer:        {true, true, false, false},
	RecipesManage:        {true, true, false, false},
	PurchasingManage:     {true, true, false, false},
	ReportView:           {true, true, false, false},
	ReportViewOwnShift:   {false, false, true, false},
	ReportViewProfit:     {true, true, false, false},
	StaffManage:          {true, true, false, false},
	DeviceManage:         {true, true, false, false},
	SettingsManage:       {true, false, false, false},
	ModuleManage:         {true, false, false, false},
	BillingManage:        {true, false, false, false},
	DataExport:           {true, false, false, false},
	AuditView:            {true, true, false, false},
	LoyaltyManage:        {true, true, false, false},
	LoyaltyRedeem:        {true, true, true, true},
	LoyaltyPointsBulk:    {true, true, false, false},
	TablesManage:         {true, true, false, false},
	TablesMoveOrder:      {true, true, true, true},
	OnlineManage:         {true, true, false, false},
	OnlineAccept:         {true, true, true, true},
	BroadcastManage:      {true, true, false, false},
	BroadcastConsent:     {true, true, true, true},
	MarketplaceManage:    {true, true, false, false},
	IntegrationManage:    {true, false, false, false},
	KitchenManage:        {true, true, false, false},
	QrOrderManage:        {true, true, false, false},
	QrOrderConfirm:       {true, true, true, true},
	QrOrderAvailability:  {true, true, true, true},
	QueueCall:            {true, true, true, true},
	AttendanceManage:     {true, true, false, false},
	AccountingView:       {true, true, false, false},
	AccountingManage:     {true, false, false, false},
	TrainingUse:          {true, true, true, true},
	DiscountManage:       {true, true, false, false},
	FinanceManage:        {true, true, false, false},
	CommissionManage:     {true, true, false, false},
	ReviewManage:         {true, true, false, false},
	PurchasingInvoiceAI:  {true, true, false, false},
	StorefrontManage:     {true, true, false, false},
	StorefrontLink:       {true, true, true, true},
	ImeiManage:           {true, true, false, false},
}

func roleIndex(r Role) int {
	switch r {
	case RoleOwner:
		return 0
	case RoleManager:
		return 1
	case RoleSupervisor:
		return 2
	case RoleCashier:
		return 3
	}
	return -1
}

// Known reports whether p is a defined permission.
func (p Permission) Known() bool { _, ok := matrix[p]; return ok }

// AllPermissions lists every permission, sorted.
func AllPermissions() []Permission {
	out := make([]Permission, 0, len(matrix))
	for p := range matrix {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// RoleHas reports whether the role grants p by default.
func RoleHas(r Role, p Permission) bool {
	i := roleIndex(r)
	row, ok := matrix[p]
	return i >= 0 && ok && row[i]
}

// PermissionSet is what a member may do: role defaults plus per-person additions and removals.
type PermissionSet map[Permission]struct{}

// Has reports whether the set holds p.
func (s PermissionSet) Has(p Permission) bool { _, ok := s[p]; return ok }

// Sorted lists the permissions, for stable output.
func (s PermissionSet) Sorted() []Permission {
	out := make([]Permission, 0, len(s))
	for p := range s {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Effective computes the rights of a member (auth-and-roles.md section 4): role defaults, plus
// permissions_add, minus permissions_remove. The owner's rights cannot be reduced, and unknown
// names (a typo, or a permission from a newer version) grant nothing.
func Effective(role Role, add, remove []string) PermissionSet {
	set := PermissionSet{}
	for p := range matrix {
		if RoleHas(role, p) {
			set[p] = struct{}{}
		}
	}
	for _, name := range add {
		if p := Permission(name); p.Known() {
			set[p] = struct{}{}
		}
	}
	if role != RoleOwner {
		for _, name := range remove {
			delete(set, Permission(name))
		}
	}
	return set
}

// CanGrant reports whether an actor may give a member the permissions in grant: only rights the
// actor holds itself ("Manajer tidak bisa memberi izin yang tidak ia miliki").
func CanGrant(actor PermissionSet, grant []string) bool {
	for _, name := range grant {
		p := Permission(name)
		if !p.Known() || !actor.Has(p) {
			return false
		}
	}
	return true
}

// CanModifyMember reports whether an actor of role actor may change a member of role target
// (role, PIN, permissions): nobody but an owner touches an owner, and a manager may not promote
// anyone to owner either (the caller checks the new role with the same function).
func CanModifyMember(actor, target Role) bool {
	if !actor.Valid() || !target.Valid() {
		return false
	}
	if actor == RoleOwner {
		return true
	}
	return target != RoleOwner
}
