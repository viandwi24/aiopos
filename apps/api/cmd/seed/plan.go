package main

import (
	"strings"

	"github.com/google/uuid"

	"pos/api/internal/platform/auth"
)

// The demo data (docs/qa/seed-spec.md). Everything is fictional: phone numbers use the block
// 0899 0000 00xx and e-mail addresses end in .invalid. No secret lives here: passwords and PINs come
// from the environment (env.go).

// seedNS makes every id deterministic, so a second run finds what the first one made and a reset
// can find exactly the rows it owns, and nothing else on a shared staging database.
var seedNS = uuid.MustParse("4d5f6c1e-8a37-5b52-9c0e-2f6a7d1b3c44")

// sid is the stable id of a seed object, from a path such as ("A", "outlet", "KSM").
func sid(parts ...string) uuid.UUID {
	return uuid.NewSHA1(seedNS, []byte(strings.Join(parts, "/")))
}

// pinKind names which environment value holds a person's PIN.
type pinKind int

const (
	pinOwner pinKind = iota
	pinManager
	pinSupervisor
	pinCashier
	pinCashier2
	pinInactive
)

// account is a person who also signs in to the admin web (email or phone plus password).
type account struct {
	key, name, email, phone string
}

// person is a member of a business. Staff who only work on the tablet have no account.
type person struct {
	key      string
	name     string
	role     auth.Role
	pin      pinKind
	account  string // account key, empty when the person only has a PIN
	inactive bool   // membership status disabled (must be refused on every device)
	// optional: left out unless its value is present in the environment
	optional bool
}

type outlet struct {
	code, name string
	archived   bool
}

type category struct {
	key, name string
}

// item is one product with its single default variant.
type item struct {
	key, name, category string
	price, cost         int64
	sku, barcode        string
	service, taxExempt  bool
	track               bool   // stock is counted (products.track_stock)
	stock, minStock     string // initial quantity and warning level, decimal text; "" when untracked
	groups              []string
	noCost              bool // leave the cost empty (shows "Tanpa modal" in the stock value)
}

type modGroup struct {
	key, name      string
	minSel, maxSel int
	options        []modOption
}

type modOption struct {
	name  string
	delta int64
}

type customer struct {
	key, name, phone string
	limit            int64
}

type business struct {
	key, name, kind, plan string
	owner                 string // person key of the owner
	outlets               []outlet
	people                []person
	categories            []category
	items                 []item
	groups                []modGroup
	customers             []customer
	settings              settings
	demoDevice            bool // a paired cashier tablet at the first outlet (needs SEED_DEVICE_TOKEN)
	// modules are switched on (status active, not trial) for the business, so testers see every feature.
	// Empty for the simple shops: they keep the plain cashier flow.
	modules []string
	// parity names the parity demo data set of this business (parity.go): "kopi" (the rich cafe), "grosir"
	// (the rich retail shop) or "" (nothing extra).
	parity string
}

// settings are the values of seed-spec section 3.1; everything else keeps the table default.
type settings struct {
	taxRateBP, serviceBP int
	autoPrint            bool
	varianceThreshold    int64
	preset               string
}

var accounts = []account{
	{key: "rani", name: "Rani Pemilik", email: "rani.qa@pos-test.invalid", phone: "0899 0000 0001"},
	{key: "budi", name: "Budi Manajer", email: "budi.qa@pos-test.invalid"},
	{key: "tono", name: "Tono Pemilik", email: "tono.qa@pos-test.invalid", phone: "0899 0000 0002"},
}

var demoSettings = settings{taxRateBP: 1100, serviceBP: 0, autoPrint: false, varianceThreshold: 5000, preset: "fnb"}

// plan returns the three businesses: A and B are Rani's (B is the small second shop), C belongs to
// another owner and is the guard of the tenant isolation tests.
func plan() []business {
	return []business{planA(), planB(), planC(), planD()}
}

func planA() business {
	return business{
		key: "A", name: "Kopi Senja Demo", kind: "fnb", plan: "grow", owner: "rani",
		settings:   demoSettings,
		demoDevice: true,
		parity:     "kopi",
		modules: []string{"fnb.tables", "fnb.kitchen", "fnb.recipes", "fnb.qr_order", "loyalty.promo", "inventory.purchasing",
			"staff.attendance", "staff.commission", "retail.bundles", "sales.storefront", "finance.accounting", "insights.daily_tally"},
		outlets: []outlet{
			{code: "KSM", name: "Senja Menteng"},
			{code: "KSL", name: "Senja Lama", archived: true},
		},
		people: []person{
			{key: "rani", name: "Rani Pemilik", role: auth.RoleOwner, pin: pinOwner, account: "rani"},
			{key: "budi", name: "Budi Manajer", role: auth.RoleManager, pin: pinManager, account: "budi"},
			{key: "sari", name: "Sari Supervisor", role: auth.RoleSupervisor, pin: pinSupervisor},
			{key: "dewi", name: "Dewi Kasir", role: auth.RoleCashier, pin: pinCashier},
			{key: "eko", name: "Eko Kasir", role: auth.RoleCashier, pin: pinCashier2},
			{key: "fitri", name: "Fitri Kasir", role: auth.RoleCashier, pin: pinInactive, inactive: true, optional: true},
		},
		categories: []category{
			{"kopi", "Kopi"}, {"nonkopi", "Non-Kopi"}, {"makanan", "Makanan"}, {"kemasan", "Kemasan"}, {"jasa", "Jasa"},
		},
		// P1 to P11 are the products of seed-spec section 5 (the QA numbers depend on them); P12 to
		// P20 are extra menu items so the cashier grid looks like a real cafe.
		items: []item{
			{key: "p1", name: "Es Kopi Susu", category: "kopi", price: 22000, cost: 9000, track: true, stock: "80", minStock: "10", groups: []string{"ukuran", "gula", "topping"}},
			{key: "p2", name: "Americano", category: "kopi", price: 18000, cost: 6000},
			{key: "p3", name: "Matcha Latte", category: "nonkopi", price: 26000, cost: 11000, groups: []string{"gula"}},
			{key: "p4", name: "Nasi Goreng", category: "makanan", price: 28000, cost: 12000},
			{key: "p5", name: "Roti Bakar", category: "makanan", price: 20000, cost: 8000, track: true, stock: "40", minStock: "8"},
			{key: "p6", name: "Mie Goreng Spesial", category: "makanan", price: 30000, cost: 13000},
			{key: "p7", name: "Air Mineral 600 ml", category: "kemasan", price: 5000, cost: 2500, sku: "SKU-AIR600", barcode: "8990000000017", taxExempt: true, track: true, stock: "48", minStock: "12"},
			{key: "p8", name: "Kopi Bubuk 250 g", category: "kemasan", price: 55000, cost: 38000, sku: "SKU-KBP250", barcode: "8990000000024", track: true, stock: "4", minStock: "5"},
			{key: "p9", name: "Biji Kopi Curah (per kg)", category: "kemasan", price: 160000, cost: 110000, track: true, stock: "12.000", minStock: "2"},
			{key: "p10", name: "Kelas Latte Art", category: "jasa", price: 150000, cost: 0, service: true},
			{key: "p11", name: "Menu Musiman Lama", category: "makanan", price: 25000, cost: 10000},
			{key: "p12", name: "Cappuccino", category: "kopi", price: 24000, cost: 9500},
			{key: "p13", name: "Caffe Latte", category: "kopi", price: 24000, cost: 9500},
			{key: "p14", name: "Kopi Hitam", category: "kopi", price: 15000, cost: 4500},
			{key: "p15", name: "Es Teh Manis", category: "nonkopi", price: 8000, cost: 2500, track: true, stock: "60", minStock: "10"},
			{key: "p16", name: "Es Jeruk", category: "nonkopi", price: 12000, cost: 4000},
			{key: "p17", name: "Coklat Panas", category: "nonkopi", price: 22000, cost: 9000},
			{key: "p18", name: "Kentang Goreng", category: "makanan", price: 18000, cost: 7000},
			{key: "p19", name: "Pisang Goreng", category: "makanan", price: 15000, cost: 5500},
			{key: "p20", name: "Sandwich Ayam", category: "makanan", price: 25000, cost: 11000},
			// P21 to P27 belong to the parity demo (parity_kopi.go): three bundles and three stocked goods
			// the purchasing demo receives. P1, P5 and P15 are stocked in the parity demo so a bundle shows "sisa".
			{key: "p21", name: "Paket Hemat", category: "makanan", price: 25000, cost: 0},
			{key: "p22", name: "Paket Sarapan", category: "makanan", price: 18000, cost: 0},
			{key: "p23", name: "Paket Keluarga", category: "makanan", price: 60000, cost: 0},
			{key: "p24", name: "Susu UHT 1 L", category: "kemasan", price: 22000, cost: 16000, sku: "SKU-SUSU1L", barcode: "8990000000048", track: true, stock: "30", minStock: "10"},
			{key: "p25", name: "Gula Pasir 1 kg", category: "kemasan", price: 18000, cost: 14000, sku: "SKU-GULA1", barcode: "8990000000055", track: true, stock: "40", minStock: "10"},
			{key: "p26", name: "Teh Celup Box", category: "kemasan", price: 15000, cost: 9000, sku: "SKU-TEHBOX", barcode: "8990000000062", track: true, stock: "25", minStock: "8", noCost: true},
			{key: "p27", name: "Roti Keju (habis)", category: "makanan", price: 17000, cost: 7000, track: true, stock: "0", minStock: "5"},
		},
		groups: []modGroup{
			{key: "ukuran", name: "Ukuran", minSel: 1, maxSel: 1, options: []modOption{{"Reguler", 0}, {"Large", 4000}}},
			{key: "gula", name: "Level gula", minSel: 1, maxSel: 1, options: []modOption{{"Normal", 0}, {"Kurang", 0}, {"Tanpa gula", 0}}},
			{key: "topping", name: "Topping", minSel: 0, maxSel: 2, options: []modOption{{"Boba", 5000}, {"Extra shot", 6000}}},
		},
		customers: []customer{
			{key: "rina", name: "Bu Rina", phone: "0899 0000 0011", limit: 200000},
			{key: "anton", name: "Pak Anton", phone: "0899 0000 0012", limit: 100000},
			{key: "lia", name: "Mbak Lia", phone: "0899 0000 0013", limit: 200000},
		},
	}
}

// planB is the small second shop of the same owner. The same PIN values as in A are used (a PIN is
// unique inside one business, not across businesses).
func planB() business {
	return business{
		key: "B", name: "Toko Uji Dua", kind: "fnb", plan: "free", owner: "rani",
		settings: demoSettings,
		outlets:  []outlet{{code: "TDP", name: "Toko Dua Pusat"}},
		people: []person{
			{key: "rani", name: "Rani Pemilik", role: auth.RoleOwner, pin: pinOwner, account: "rani"},
			{key: "bayu", name: "Bayu Manajer", role: auth.RoleManager, pin: pinManager},
			{key: "sinta", name: "Sinta Supervisor", role: auth.RoleSupervisor, pin: pinSupervisor},
			{key: "gita", name: "Gita Kasir", role: auth.RoleCashier, pin: pinCashier},
			{key: "hana", name: "Hana Kasir", role: auth.RoleCashier, pin: pinCashier2},
		},
		categories: []category{{"minuman", "Minuman"}, {"makanan", "Makanan"}},
		items: []item{
			{key: "b1", name: "Es Teh Manis", category: "minuman", price: 6000, cost: 2000},
			{key: "b2", name: "Kopi Tubruk", category: "minuman", price: 10000, cost: 3500},
			{key: "b3", name: "Air Mineral 600 ml", category: "minuman", price: 5000, cost: 2500, sku: "SKU-TDP-AIR", barcode: "8990000000031", taxExempt: true, track: true, stock: "24", minStock: "6"},
			{key: "b4", name: "Mie Instan Telur", category: "makanan", price: 15000, cost: 6000},
			{key: "b5", name: "Roti Isi Cokelat", category: "makanan", price: 12000, cost: 5000},
		},
	}
}

// planD is the rich retail shop of the parity demo (PAR-25): units and wholesale prices, customer price
// types, serial numbers, two taxes, customer import. Same owner as A and B.
func planD() business {
	return business{
		key: "D", name: "Toko Grosir Demo", kind: "retail", plan: "grow", owner: "rani",
		settings: settings{taxRateBP: 1000, serviceBP: 0, varianceThreshold: 5000, preset: "retail"},
		parity:   "grosir",
		modules:  []string{"retail.units", "retail.price_types", "retail.imei", "inventory.purchasing", "finance.accounting", "insights.daily_tally"},
		outlets:  []outlet{{code: "TGP", name: "Grosir Pusat"}, {code: "TGC", name: "Grosir Cabang"}},
		people: []person{
			{key: "rani", name: "Rani Pemilik", role: auth.RoleOwner, pin: pinOwner, account: "rani"},
			{key: "wawan", name: "Wawan Manajer", role: auth.RoleManager, pin: pinManager},
			{key: "yuni", name: "Yuni Kasir", role: auth.RoleCashier, pin: pinCashier},
			{key: "zaki", name: "Zaki Kasir", role: auth.RoleCashier, pin: pinCashier2},
		},
		categories: []category{{"sembako", "Sembako"}, {"minuman", "Minuman"}, {"rumah", "Rumah Tangga"}, {"elektronik", "Elektronik"}},
		items: []item{
			{key: "d1", name: "Mie Instan Goreng", category: "sembako", price: 3500, cost: 2800, sku: "SKU-MIE", barcode: "8990000001014", track: true, stock: "480", minStock: "80"},
			{key: "d2", name: "Beras Premium", category: "sembako", price: 14000, cost: 12000, sku: "SKU-BERAS", track: true, stock: "300", minStock: "50"},
			{key: "d3", name: "Minyak Goreng", category: "sembako", price: 18000, cost: 15500, sku: "SKU-MINYAK", track: true, stock: "120", minStock: "20"},
			{key: "d4", name: "Air Mineral 600 ml", category: "minuman", price: 3000, cost: 2000, sku: "SKU-D-AIR600", barcode: "8990000001021", taxExempt: true, track: true, stock: "240", minStock: "48"},
			{key: "d5", name: "Gula Pasir", category: "sembako", price: 16000, cost: 13500, sku: "SKU-GULA", track: true, stock: "200", minStock: "40"},
			{key: "d6", name: "Telur Ayam (per kg)", category: "sembako", price: 28000, cost: 25000, sku: "SKU-TELUR", track: true, stock: "60", minStock: "10"},
			{key: "d7", name: "Tepung Terigu 1 kg", category: "sembako", price: 12000, cost: 9800, sku: "SKU-TEPUNG", track: true, stock: "90", minStock: "20"},
			{key: "d8", name: "Teh Celup Box", category: "minuman", price: 12000, cost: 9000, sku: "SKU-D-TEH", track: true, stock: "70", minStock: "15"},
			{key: "d9", name: "Sabun Cuci Piring", category: "rumah", price: 8000, cost: 6000, sku: "SKU-SABUN", barcode: "8990000001038", track: true, stock: "100", minStock: "20"},
			{key: "d10", name: "Kopi Sachet (renceng)", category: "minuman", price: 14000, cost: 11000, sku: "SKU-KOPISCT", track: true, stock: "80", minStock: "20"},
			{key: "d11", name: "Ponsel Android 128GB", category: "elektronik", price: 2500000, cost: 2200000, sku: "SKU-HP128", track: true, stock: "4", minStock: "1"},
			{key: "d12", name: "Ponsel Android 64GB", category: "elektronik", price: 1800000, cost: 1550000, sku: "SKU-HP64", track: true, stock: "4", minStock: "1"},
			{key: "d13", name: "Laptop 14 inci", category: "elektronik", price: 6000000, cost: 5300000, sku: "SKU-LTP14", track: true, stock: "3", minStock: "1"},
		},
		customers: []customer{
			{key: "toko1", name: "Toko Makmur", phone: "0899 0000 0031"},
			{key: "toko2", name: "Warung Bu Sari", phone: "0899 0000 0032"},
			{key: "toko3", name: "Kios Pak Joko", phone: "0899 0000 0033"},
			{key: "toko4", name: "Warung Sembako Mawar", phone: "0899 0000 0034"},
			{key: "umum1", name: "Ibu Hartini", phone: "0899 0000 0035"},
			{key: "bebas1", name: "Pak Dedi", phone: "0899 0000 0036"},
		},
	}
}

// planC belongs to another owner. Its names start with ZZ-Bocor and must never show up for A or B.
func planC() business {
	return business{
		key: "C", name: "Warung Tetangga", kind: "other", plan: "free", owner: "tono",
		settings: settings{preset: "other"},
		outlets:  []outlet{{code: "WRP", name: "Warung Pusat"}},
		people: []person{
			{key: "tono", name: "Tono Pemilik", role: auth.RoleOwner, pin: pinOwner, account: "tono"},
		},
		categories: []category{{"umum", "ZZ-Bocor Kategori"}},
		items:      []item{{key: "c1", name: "ZZ-Bocor Produk", category: "umum", price: 10000, cost: 4000}},
		customers:  []customer{{key: "bocor", name: "ZZ-Bocor Pelanggan", phone: "0899 0000 0021"}},
	}
}

// discountLimitBP is the approval limit of a role (seed-spec section 3.1, decision #62).
func discountLimitBP(r auth.Role) int {
	switch r {
	case auth.RoleOwner:
		return 10000
	case auth.RoleManager:
		return 5000
	case auth.RoleSupervisor:
		return 2000
	}
	return 0
}
