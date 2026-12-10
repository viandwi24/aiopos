import { withProduct } from "@pos/config/product";
import { id } from "./id.js";
import { kasir } from "./kasir.js";
import { kasirBills } from "./kasir-bills.js";
import { kasirCustomers } from "./kasir-customers.js";
import { kasirTraining } from "./kasir-training.js";
import { perangkat } from "./perangkat.js";
import { pin } from "./pin.js";

// pasang and peran are not here: only the pairing screen and the lazily loaded role screens use them, so they import
// their own file (`#lib/messages/pasang.js`) and stay out of the cashier's first load.
export const messages = {
  ...id,
  kasir: { ...kasir, ...kasirBills, ...kasirCustomers, ...kasirTraining },
  perangkat,
  pin,
};

/** A message with the product name filled in. */
export const text = withProduct;

/** Fill `{name}`-style holes: `fill(m.cart.less, { name: "Kopi" })`. An unknown hole stays as it is. */
export function fill(template: string, values: Readonly<Record<string, string | number>>): string {
  return template.replace(/\{(\w+)\}/g, (hole, key: string) => (key in values ? String(values[key]) : hole));
}
