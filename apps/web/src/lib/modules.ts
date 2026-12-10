// Modules this app ships. Which ones are on for a business is read from the server (`GET /modules`, see
// platform/modules.svelte.ts) and set with `registry.setActive(ids)`; until then every slot is empty.
// See docs/architecture/module-system.md.
import { type ModuleDefinition, ModuleRegistry } from "@pos/ui/modules";
import { DAILY_TALLY } from "./platform/api.js";

const dailyTally: ModuleDefinition = {
  id: DAILY_TALLY,
  // A lazy import: the card is only downloaded when the module is on and the home page renders its slot.
  slots: { "owner.home_cards": () => import("./platform/tally-card.svelte") },
};

const recipes: ModuleDefinition = {
  id: "fnb.recipes",
  slots: { "owner.home_cards": () => import("./recipes/low-card.svelte") },
};

const purchasing: ModuleDefinition = {
  id: "inventory.purchasing",
  slots: { "owner.home_cards": () => import("./purchasing/due-card.svelte") },
};

const kitchen: ModuleDefinition = {
  id: "fnb.kitchen",
  slots: { "owner.home_cards": () => import("./kitchen/wait-card.svelte") },
};

export const registry = new ModuleRegistry([dailyTally, recipes, purchasing, kitchen]);
