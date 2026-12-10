// A cart that pays with points writes `loyalty.redeem` in the same local transaction as the paid order. Importing
// this file registers the hook; the module's slot components do, so it is live whenever the module is on.
import { registerSaleHook } from "../../cashier/sale-hooks";
import { redeemMutation } from "./logic";

registerSaleHook(redeemMutation);
