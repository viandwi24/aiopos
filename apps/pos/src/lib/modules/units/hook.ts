// What the cashier asks synchronously: the unit setup of a variant, the unit a scanned code names, the price of a line
// from its unit and quantity, and the extra mutation of a paid cart. The slot component fills `state.ts` from the local
// store; importing this file registers the hooks, so they are live whenever the module's chunk is loaded. While the
// module is off its chunk never loads and these hooks never exist: the cashier is the cashier without the module.
import { registerLinePriceHook } from "../../cashier/line-price";
import { registerSaleHook } from "../../cashier/sale-hooks";
import { registerUnitBarcodeHook, registerUnitsHook } from "../../cashier/unit-hooks";
import { registry } from "../index";
import { linesMutation, unitLinePrice } from "./logic";
import { UNITS_KEY } from "./rows";
import { codeOf, rowOf, setupOf } from "./state";

/** The module is on for this business (the registry knows it from the `business_module` entity). */
const on = (): boolean => registry.isActive(UNITS_KEY);

registerUnitsHook((variantId) => (on() ? setupOf(variantId) : null));
registerUnitBarcodeHook((code) => (on() ? (codeOf(code) ?? null) : null));
registerLinePriceHook((line) => (on() ? unitLinePrice(line, rowOf(line.variant_id)) : null));
registerSaleHook((cart) => (on() ? linesMutation(cart) : []));
