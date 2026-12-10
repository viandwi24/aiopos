// Shared fixtures for the setup tests.
import { MODULE_SETUPS } from "./modules/index.js";
import type { CurrentState, SetupModule } from "./types-plan.js";

export const KEYS = Object.keys(MODULE_SETUPS);

export function serverModules(active: string[] = [], extra: SetupModule[] = []): SetupModule[] {
  return [
    ...KEYS.map((key) => ({
      key,
      name: key,
      depends_on: MODULE_SETUPS[key]?.dependsOn ?? [],
      active: active.includes(key),
    })),
    ...extra,
  ];
}

export function currentState(over: Partial<CurrentState> = {}): CurrentState {
  return {
    preset: "retail",
    orderTypesEnabled: false,
    serviceOrderTypes: [],
    taxRateBp: 0,
    serviceChargeBp: 0,
    taxName: "Pajak",
    taxInclusive: false,
    paymentMethods: [
      { code: "cash", name: "Tunai", kind: "cash", active: true },
      { code: "card", name: "Kartu (EDC)", kind: "manual", active: false },
      { code: "transfer", name: "Transfer", kind: "manual", active: false },
      { code: "qris", name: "QRIS", kind: "qris", active: false },
    ],
    categories: [],
    modules: serverModules(),
    ...over,
  };
}
