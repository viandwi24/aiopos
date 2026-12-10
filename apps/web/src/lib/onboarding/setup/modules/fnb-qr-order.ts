import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const fnbQrOrderSetup: ModuleSetup = {
  key: "fnb.qr_order",
  group: "fnb",
  questionKey: "setup.modules.fnb_qr_order.question",
  descriptionKey: "setup.modules.fnb_qr_order.description",
  illustration: "module-fnb-qr-order",
  weight: 30,
  fit: fitMapOf("fnb.qr_order"),
  triggers: { selling: ["dine_in"] },
  dependsOn: ["fnb.tables"],
  effects: [{ kind: "enable_module" }],
  nextSteps: [{ labelKey: "setup.next.printQr", href: "/admin/pesan-qr" }],
};
