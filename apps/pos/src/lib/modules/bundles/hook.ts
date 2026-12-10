// What the receipt asks of the module synchronously: the contents of a bundle line. Importing this file registers the
// hook, so it is live whenever the module's chunk is loaded; it answers nothing while the module is off.

import { registerReceiptLineDetails } from "../../cashier/print/receipt-lines";
import { fill } from "../../messages/index";
import { registry } from "../index";
import { bundlesMessages as m } from "./messages";
import { BUNDLES_KEY } from "./rows";
import { contentsOf } from "./state";

registerReceiptLineDetails((line) => {
  if (!registry.isActive(BUNDLES_KEY)) return [];
  const items = contentsOf(line.product_id);
  return items ? [fill(m.contents, { items })] : [];
});
