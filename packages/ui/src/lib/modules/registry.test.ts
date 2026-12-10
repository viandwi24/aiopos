import { describe, expect, test } from "bun:test";
import { type ModuleDefinition, ModuleRegistry, type SlotComponent } from "./registry.js";

const component = (name: string): SlotComponent => ({ name }) as unknown as SlotComponent;
const loaderOf = (name: string) => () => Promise.resolve({ default: component(name) });

const tables: ModuleDefinition = {
  id: "fnb.tables",
  slots: { "cashier.order_header": loaderOf("TableBadge"), "cashier.order_actions": loaderOf("MoveTable") },
};
const loyalty: ModuleDefinition = {
  id: "loyalty.points",
  slots: {
    "cashier.order_header": loaderOf("PointsBadge"),
    "cashier.payment_panel": loaderOf("RedeemPoints"),
  },
};

describe("ModuleRegistry", () => {
  test("a slot is empty while no module is on", () => {
    const registry = new ModuleRegistry([tables, loyalty]);
    expect(registry.entries("cashier.order_header")).toEqual([]);
  });

  test("only active modules show up, in registration order", () => {
    const registry = new ModuleRegistry([tables, loyalty]);
    registry.setActive(["loyalty.points", "fnb.tables"]);
    expect(registry.entries("cashier.order_header").map((e) => e.moduleId)).toEqual([
      "fnb.tables",
      "loyalty.points",
    ]);
    registry.setActive(["loyalty.points"]);
    expect(registry.entries("cashier.order_header").map((e) => e.moduleId)).toEqual(["loyalty.points"]);
    expect(registry.entries("cashier.order_actions")).toEqual([]);
  });

  test("turning a module off hides it and turning it on again brings it back", () => {
    const registry = new ModuleRegistry([tables]);
    registry.setActive(["fnb.tables"]);
    registry.setActive([]);
    expect(registry.isActive("fnb.tables")).toBe(false);
    registry.setActive(["fnb.tables"]);
    expect(registry.entries("cashier.order_actions")).toHaveLength(1);
  });

  test("ids this app does not ship are ignored", () => {
    const registry = new ModuleRegistry([tables]);
    registry.setActive(["fnb.tables", "kitchen.display"]);
    expect(registry.isActive("kitchen.display")).toBe(false);
    expect(registry.entries("cashier.order_header")).toHaveLength(1);
  });

  test("a component is not imported until its entry is loaded, and only once", async () => {
    let imports = 0;
    const counted: ModuleDefinition = {
      id: "demo.one",
      slots: {
        "admin.nav": () => {
          imports += 1;
          return Promise.resolve({ default: component("Nav") });
        },
      },
    };
    const registry = new ModuleRegistry([counted]);
    registry.setActive(["demo.one"]);
    const [entry] = registry.entries("admin.nav");
    expect(imports).toBe(0);
    const first = await entry?.load();
    const second = await registry.entries("admin.nav")[0]?.load();
    expect(imports).toBe(1);
    expect(second).toBe(first);
  });

  test("a module that is off is never imported", () => {
    let imports = 0;
    const off: ModuleDefinition = {
      id: "demo.off",
      slots: {
        "admin.nav": () => {
          imports += 1;
          return Promise.resolve({ default: component("Nav") });
        },
      },
    };
    const registry = new ModuleRegistry([off]);
    registry.entries("admin.nav");
    expect(imports).toBe(0);
  });

  test("a failed import is tried again next time", async () => {
    let calls = 0;
    const flaky: ModuleDefinition = {
      id: "demo.flaky",
      slots: {
        "owner.home_cards": () => {
          calls += 1;
          return calls === 1
            ? Promise.reject(new Error("offline"))
            : Promise.resolve({ default: component("Card") });
        },
      },
    };
    const registry = new ModuleRegistry([flaky]);
    registry.setActive(["demo.flaky"]);
    await expect(registry.entries("owner.home_cards")[0]?.load()).rejects.toThrow("offline");
    await expect(registry.entries("owner.home_cards")[0]?.load()).resolves.toBeDefined();
    expect(calls).toBe(2);
  });

  test("duplicate ids and unknown slots are rejected when the registry is built", () => {
    expect(() => new ModuleRegistry([tables, tables])).toThrow("registered twice");
    const bad = { id: "demo.bad", slots: { "cashier.footer": loaderOf("X") } } as unknown as ModuleDefinition;
    expect(() => new ModuleRegistry([bad])).toThrow('unknown slot "cashier.footer"');
  });
});
