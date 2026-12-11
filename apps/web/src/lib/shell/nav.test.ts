import { describe, expect, test } from "bun:test";
import { currentItem, initials, isHere, moreFor, NAV, navFor } from "./nav.js";

describe("admin navigation", () => {
  test("the owner sees every entry, settings and modules included", () => {
    const ids = navFor({ role: "owner" }).flatMap((g) => g.items.map((i) => i.id));
    expect(ids).toContain("settings");
    expect(ids).toContain("modules");
    // Entries of a module appear only while that module is on (modules are off by default).
    expect(ids).not.toContain("ingredients");
    // The shown entries are the ones that are neither a module's nor behind "Lainnya", plus "Lainnya" itself.
    expect(ids.length).toBe(
      NAV.filter((g) => !g.overflow)
        .flatMap((g) => g.items)
        .filter((i) => i.module === undefined).length,
    );
  });

  test("the owner with every module off sees at most 12 entries, and no group of modules", () => {
    const groups = navFor({ role: "owner" });
    const ids = groups.flatMap((g) => g.items.map((i) => i.id));
    expect(ids.length).toBeLessThanOrEqual(12);
    expect(groups.map((g) => g.id)).toEqual(["main", "sell", "business"]);
    expect(ids).toEqual([
      "home",
      "orders",
      "reports",
      "products",
      "stock",
      "customers",
      "cash",
      "staff",
      "devices",
      "modules",
      "settings",
      "more",
    ]);
  });

  test("rarely used entries are behind Lainnya, not in the menu, and keep their permissions", () => {
    const menu = navFor({ role: "owner" }).flatMap((g) => g.items.map((i) => i.id));
    for (const id of [
      "payments",
      "digital-payments",
      "reconcile",
      "sync-review",
      "audit",
      "data",
      "integrations",
      "billing",
    ])
      expect(menu).not.toContain(id);
    expect(moreFor({ role: "owner" }).map((i) => i.id)).toEqual([
      "billing",
      "sync-review",
      "payments",
      "digital-payments",
      "reconcile",
      "audit",
      "data",
      "integrations",
      "reviews",
    ]);
    // A manager has no billing, data or integrations; a cashier has none of them, so no "Lainnya" at all.
    expect(moreFor({ role: "manager" }).map((i) => i.id)).toEqual([
      "sync-review",
      "payments",
      "reconcile",
      "audit",
      "reviews",
    ]);
    expect(moreFor({ role: "cashier" })).toEqual([]);
    expect(navFor({ role: "cashier" }).flatMap((g) => g.items.map((i) => i.id))).not.toContain("more");
    expect(moreFor(null)).toEqual([]);
  });

  test("modules sit in their own group, Tambahan, which only exists while one is on", () => {
    const on = new Set(["fnb.tables", "sales.online_orders"]);
    const groups = navFor({ role: "owner" }, NAV, on);
    const extra = groups.find((g) => g.id === "extra");
    expect(extra?.label).toBe("Tambahan");
    expect(extra?.items.map((i) => i.id)).toEqual(["tables", "online"]);
    expect(groups.find((g) => g.id === "sell")?.items.map((i) => i.id)).not.toContain("tables");
    expect(groups.map((g) => g.id)).toEqual(["main", "sell", "extra", "business"]);
    // Every module entry is in the Tambahan group.
    for (const g of NAV)
      if (g.id !== "extra") expect(g.items.filter((i) => i.module !== undefined)).toEqual([]);
  });

  test("every entry has its own icon", () => {
    const icons = NAV.flatMap((g) => g.items.map((i) => i.icon));
    expect(new Set(icons).size).toBe(icons.length);
  });

  test("a module's entry shows when the module is on and the member holds a permission", () => {
    const on = new Set(["fnb.recipes"]);
    const ids = (role: "owner" | "manager" | "supervisor" | "cashier") =>
      navFor({ role }, NAV, on).flatMap((g) => g.items.map((i) => i.id));
    expect(ids("owner")).toContain("ingredients");
    expect(ids("manager")).toContain("ingredients");
    expect(ids("supervisor")).toContain("ingredients"); // stock.adjust reads ingredients
    expect(ids("cashier")).not.toContain("ingredients");
  });

  test("Akuntansi shows only while finance.accounting is on, to owner and manager", () => {
    const ids = (role: "owner" | "manager" | "supervisor" | "cashier", on: string[]) =>
      navFor({ role }, NAV, new Set(on)).flatMap((g) => g.items.map((i) => i.id));
    expect(ids("owner", [])).not.toContain("accounting");
    expect(ids("owner", ["finance.accounting"])).toContain("accounting");
    expect(ids("manager", ["finance.accounting"])).toContain("accounting");
    expect(ids("supervisor", ["finance.accounting"])).not.toContain("accounting");
    expect(ids("cashier", ["finance.accounting"])).not.toContain("accounting");
  });

  test("Absensi shows only while staff.attendance is on, and only to those who may manage it", () => {
    const ids = (role: "owner" | "manager" | "supervisor" | "cashier", on: string[]) =>
      navFor({ role }, NAV, new Set(on)).flatMap((g) => g.items.map((i) => i.id));
    expect(ids("owner", [])).not.toContain("attendance");
    expect(ids("owner", ["staff.attendance"])).toContain("attendance");
    expect(ids("manager", ["staff.attendance"])).toContain("attendance");
    expect(ids("supervisor", ["staff.attendance"])).not.toContain("attendance");
    expect(ids("cashier", ["staff.attendance"])).not.toContain("attendance");
  });

  test("Pengaturan is offered to a role that has only discount.manage, not to a supervisor or cashier", () => {
    const ids = (role: "manager" | "supervisor" | "cashier") =>
      navFor({ role }).flatMap((g) => g.items.map((i) => i.id));
    expect(ids("manager")).toContain("settings");
    expect(ids("supervisor")).not.toContain("settings");
    expect(ids("cashier")).not.toContain("settings");
  });

  test("without the server's list the role defaults decide", () => {
    const manager = navFor({ role: "manager" }).flatMap((g) => g.items.map((i) => i.id));
    // A manager holds discount.manage, so Pengaturan opens for the Diskon tab only (the page hides the rest).
    expect(manager).toContain("settings");
    expect(manager).not.toContain("modules");
    expect(manager).toContain("staff");
    // customer.manage is every role's by default.
    expect(navFor({ role: "cashier" }).flatMap((g) => g.items.map((i) => i.id))).toEqual([
      "home",
      "customers",
    ]);
    expect(navFor(null)).toEqual([]);
    const supervisor = navFor({ role: "supervisor" }).flatMap((g) => g.items.map((i) => i.id));
    expect(supervisor).toEqual(["home", "orders", "stock", "customers", "cash"]);
  });

  test("the effective permissions of the session win over the role", () => {
    // A manager whose owner took staff.manage away and gave module.manage.
    const perms = ["report.view", "catalog.manage", "module.manage"];
    const ids = navFor({ role: "manager", permissions: perms }).flatMap((g) => g.items.map((i) => i.id));
    expect(ids).toContain("modules");
    expect(ids).not.toContain("staff");
    expect(ids).toContain("reports");
    // A cashier given report.view_own_shift sees transactions and shifts.
    const cashier = navFor({ role: "cashier", permissions: ["report.view_own_shift"] }).flatMap((g) =>
      g.items.map((i) => i.id),
    );
    expect(cashier).toEqual(["home", "orders", "cash"]);
  });

  test("entries without a screen yet have no link (drawn as Segera, never a fake page)", () => {
    const soon = NAV.flatMap((g) => g.items)
      .filter((i) => i.href === null)
      .map((i) => i.id);
    expect(soon).not.toContain("stock");
  });

  test("the home is only itself; other entries own their sub-pages", () => {
    expect(isHere("/admin", "/admin")).toBe(true);
    expect(isHere("/admin", "/admin/produk")).toBe(false);
    expect(isHere("/admin/produk", "/admin/produk/123")).toBe(true);
    expect(isHere("/admin/staf", "/admin/stafx")).toBe(false);
    expect(isHere(null, "/admin")).toBe(false);
    expect(currentItem("/admin/pengaturan")?.id).toBe("settings");
    expect(currentItem("/elsewhere")).toBeNull();
    // A deeper entry wins: the data page is not also "Pengaturan".
    expect(currentItem("/admin/pengaturan/data")?.id).toBe("data");
    // A page behind Lainnya still names itself in the top bar.
    expect(currentItem("/admin/audit")?.id).toBe("audit");
    expect(currentItem("/admin/lainnya")?.id).toBe("more");
    expect(isHere("/admin/pengaturan", "/admin/pengaturan/data")).toBe(false);
    expect(isHere("/admin/pengaturan", "/admin/pengaturan")).toBe(true);
  });

  test("avatar letters", () => {
    expect(initials("Kopi Senja")).toBe("KS");
    expect(initials("warung")).toBe("W");
    expect(initials("  ")).toBe("");
  });
});
