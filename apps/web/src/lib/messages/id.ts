import { account } from "./account.js";
import { accounting } from "./accounting.js";
import { attendance } from "./attendance.js";
import { auth } from "./auth.js";
import { billing } from "./billing.js";
import { broadcast } from "./broadcast.js";
import { bundles } from "./bundles.js";
import { catalog } from "./catalog.js";
import { commission } from "./commission.js";
import { common } from "./common.js";
import { customerImport } from "./customer-import.js";
import { customers } from "./customers.js";
import { data } from "./data.js";
import { devices } from "./devices.js";
import { discountPresets } from "./discount-presets.js";
import { files } from "./files.js";
import { finance } from "./finance.js";
import { home } from "./home.js";
import { imei } from "./imei.js";
import { imports } from "./imports.js";
import { integrations } from "./integrations.js";
import { kitchen } from "./kitchen.js";
import { labels } from "./labels.js";
import { loyalty } from "./loyalty.js";
import { marketplace } from "./marketplace.js";
import { modifiers } from "./modifiers.js";
import { onboarding } from "./onboarding.js";
import { online } from "./online.js";
import { orders } from "./orders.js";
import { owner } from "./owner.js";
import { paymentMethods } from "./payment-methods.js";
import { payments } from "./payments.js";
import { piti } from "./piti.js";
import { platform } from "./platform.js";
import { pricetypes } from "./pricetypes.js";
import { purchasing } from "./purchasing.js";
import { qrOrder } from "./qr-order.js";
import { reauth } from "./reauth.js";
import { receipts } from "./receipts.js";
import { recipes } from "./recipes.js";
import { reconcile } from "./reconcile.js";
import { reports } from "./reports.js";
import { reviews } from "./reviews.js";
import { settings } from "./settings.js";
import { setup } from "./setup.js";
import { setupUi } from "./setup-ui.js";
import { shell } from "./shell.js";
import { shifts } from "./shifts.js";
import { staff } from "./staff.js";
import { stock } from "./stock.js";
import { storefront } from "./storefront.js";
import { syncReview } from "./sync-review.js";
import { tables } from "./tables.js";
import { units } from "./units.js";

// All user-facing text of the web app, in Indonesian. Screens import from here, never write words in
// markup. `{name}` is filled with the product name from @pos/config (see index.ts).
export const id = {
  finance,
  billing,
  broadcast,
  marketplace,
  qrOrder,
  auth,
  catalog,
  common,
  customers,
  customerImport,
  data,
  devices,
  home,
  imports,
  integrations,
  accounting,
  attendance,
  commission,
  kitchen,
  labels,
  loyalty,
  units,
  imei,
  bundles,
  pricetypes,
  online,
  modifiers,
  onboarding,
  orders,
  owner,
  discountPresets,
  files,
  paymentMethods,
  payments,
  piti,
  reconcile,
  platform,
  reauth,
  receipts,
  reviews,
  account,
  purchasing,
  recipes,
  reports,
  settings,
  setup,
  setupUi,
  shell,
  tables,
  shifts,
  staff,
  stock,
  storefront,
  syncReview,
  public: {
    title: "{name}",
    lead: "Kasir untuk usaha kecil yang tetap berjalan saat internet putus. Daftar, buat usaha, dan mulai berjualan hari ini.",
    register: "Daftar gratis",
    login: "Masuk",
    toExample: "Lihat contoh komponen",
  },
  admin: {
    title: "Back office",
    nav: {
      dashboard: "Ringkasan",
      products: "Produk",
      devices: "Perangkat",
      staff: "Staf",
      modules: "Modul",
      orders: "Pesanan",
    },
    navLabel: "Menu utama",
  },
  example: {
    title: "Contoh komponen",
    back: "Kembali",
  },
} as const;
