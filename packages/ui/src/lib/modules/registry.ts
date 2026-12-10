// UI slot registry (docs/architecture/module-system.md section 3.4, ADR-0010).
// The core decides where a module may show up (the slots below); a module only says which component
// goes in which slot. A component is a lazy import, so a module that is off is never downloaded
// by the screen, and a module that is on is loaded when its slot first renders.
import type { Component } from "svelte";
import { SvelteSet } from "svelte/reactivity";

/** Every place a module may add UI. Adding one is a core change (and a doc change), never a module's. */
export const SLOTS = [
  "cashier.nav",
  "cashier.order_header",
  "cashier.line_actions",
  "cashier.order_actions",
  "cashier.payment_panel",
  "cashier.after_payment",
  "cashier.bill_list",
  "admin.nav",
  "admin.settings",
  "owner.home_cards",
  "cashier.product_unit_picker",
] as const;

export type SlotName = (typeof SLOTS)[number];

// A slot component takes whatever props its slot passes (the slot decides, see `<Slot props>`).
// biome-ignore lint/suspicious/noExplicitAny: props differ per slot; the slot owner types them
export type SlotComponent = Component<any>;

/** `() => import("./badge.svelte")`: the dynamic import is what keeps the component out of the main bundle. */
export type SlotLoader = () => Promise<{ default: SlotComponent }>;

export type ModuleDefinition = {
  /** Same id as `business_modules.module_id`, for example `fnb.tables`. */
  id: string;
  slots: Partial<Record<SlotName, SlotLoader>>;
};

export type SlotEntry = { moduleId: string; load: () => Promise<SlotComponent> };

export class ModuleRegistry {
  readonly #modules = new Map<string, ModuleDefinition>();
  readonly #active = new SvelteSet<string>();
  readonly #loaded = new Map<string, Promise<SlotComponent>>();

  constructor(modules: readonly ModuleDefinition[] = []) {
    for (const module of modules) {
      if (this.#modules.has(module.id)) throw new Error(`module "${module.id}" is registered twice`);
      for (const slot of Object.keys(module.slots))
        if (!(SLOTS as readonly string[]).includes(slot))
          throw new Error(`module "${module.id}" uses unknown slot "${slot}"`);
      this.#modules.set(module.id, module);
    }
  }

  /**
   * Sets which modules are on for this business (from `business_modules`, via sync). Ids this app does
   * not know are ignored: the server may know a module that this app version does not ship.
   */
  setActive(ids: Iterable<string>): void {
    const next = new Set([...ids].filter((id) => this.#modules.has(id)));
    for (const id of [...this.#active]) if (!next.has(id)) this.#active.delete(id);
    for (const id of next) this.#active.add(id);
  }

  isActive(id: string): boolean {
    return this.#active.has(id);
  }

  /** The components to render in a slot: active modules only, in registration order. Reactive. */
  entries(slot: SlotName): SlotEntry[] {
    const result: SlotEntry[] = [];
    for (const module of this.#modules.values()) {
      const loader = module.slots[slot];
      if (loader === undefined || !this.#active.has(module.id)) continue;
      result.push({ moduleId: module.id, load: () => this.#load(module.id, slot, loader) });
    }
    return result;
  }

  #load(id: string, slot: SlotName, loader: SlotLoader): Promise<SlotComponent> {
    const key = `${id}\u0000${slot}`;
    let promise = this.#loaded.get(key);
    if (promise === undefined) {
      promise = loader().then((m) => m.default);
      // A failed import (for example offline, chunk not cached) is retried the next time the slot renders.
      promise.catch(() => this.#loaded.delete(key));
      this.#loaded.set(key, promise);
    }
    return promise;
  }
}
