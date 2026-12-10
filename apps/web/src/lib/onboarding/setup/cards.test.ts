import { describe, expect, test } from "bun:test";
import { defaultModuleAnswers, MAX_MAIN_CARDS, pickCards, setModuleAnswer } from "./cards.js";
import { emptyAnswers } from "./plan.js";
import { currentState, serverModules } from "./testkit.js";
import type { BusinessSubtype, SellingWay, TeamSize } from "./types.js";
import type { SetupAnswers } from "./types-plan.js";

function answers(
  subtype: BusinessSubtype,
  selling: SellingWay[] | null = null,
  team: TeamSize | null = null,
): SetupAnswers {
  return { ...emptyAnswers(currentState(), subtype), selling, team };
}
const mods = serverModules();
const keys = (cards: { key: string }[]) => cards.map((c) => c.key);

describe("pickCards", () => {
  test("jajanan by default has no preselected card", () => {
    const { main, more } = pickCards(answers("jajanan", ["takeaway"]), mods);
    expect([...main, ...more].some((c) => c.preselected)).toBe(false);
    expect(defaultModuleAnswers([...main, ...more])).toEqual({});
  });

  test("kafe + dine in preselects tables with the table count at 10", () => {
    const a = answers("kafe", ["dine_in", "takeaway"]);
    const { main, more } = pickCards(a, mods);
    expect(main[0]?.key).toBe("fnb.tables");
    expect(main[0]?.preselected).toBe(true);
    const def = defaultModuleAnswers([...main, ...more]);
    expect(def["fnb.tables"]).toEqual({ answer: "yes", inputs: { count: 10 } });
    expect(Object.keys(def)).toEqual(["fnb.tables"]);
  });

  test("kafe without dine in holds tables back (not on the main path)", () => {
    const { main, more } = pickCards(answers("kafe", ["takeaway"]), mods);
    expect(keys(main)).not.toContain("fnb.tables");
    expect(keys(more)).toContain("fnb.tables");
    expect([...main, ...more].find((c) => c.key === "fnb.tables")?.preselected).toBe(false);
  });

  test("at most six main cards and every server module appears exactly once", () => {
    for (const subtype of ["kafe", "restoran", "fashion", "grosir"] as const) {
      const { main, more } = pickCards(
        answers(subtype, ["dine_in", "delivery_apps", "online_store"], "small"),
        mods,
      );
      expect(main.length).toBeLessThanOrEqual(MAX_MAIN_CARDS);
      const all = keys([...main, ...more]);
      expect(all.sort()).toEqual(mods.map((m) => m.key).sort());
    }
  });

  test("order: preselected, then triggered, then weight", () => {
    const { main } = pickCards(answers("restoran", ["dine_in"]), mods);
    expect(keys(main).slice(0, 2)).toEqual(["fnb.tables", "fnb.kitchen"]);
  });

  test("answers lift hidden modules to offered", () => {
    const base = pickCards(answers("kelontong"), mods);
    expect(keys([...base.main, ...base.more])).toContain("sales.storefront");
    expect(keys(base.main)).not.toContain("sales.storefront");
    const lifted = pickCards(answers("kelontong", ["online_store", "delivery_apps"]), mods);
    const c = lifted.main.find((x) => x.key === "sales.storefront");
    expect(c?.fit).toBe("offer");
    expect(c?.triggered).toBe(true);
  });

  test("team answer raises attendance but never commission for a kind that hides it", () => {
    const withTeam = pickCards(answers("kafe", null, "small"), mods);
    expect(keys(withTeam.main)).toContain("staff.attendance");
    expect(keys(withTeam.main)).not.toContain("staff.commission");
    const salon = pickCards(answers("salon", null, "small"), mods);
    expect(keys(salon.main)).toContain("staff.commission");
    const solo = pickCards(answers("salon", null, "solo"), mods);
    expect(keys(solo.main)).not.toContain("staff.commission");
  });

  test("marketplace is a mock and never preselected", () => {
    const { main, more } = pickCards(answers("grosir", ["marketplace"]), mods);
    const c = [...main, ...more].find((x) => x.key === "sales.marketplace");
    expect(c?.mock).toBe(true);
    expect(c?.preselected).toBe(false);
  });

  test("daily tally stays out of the main path", () => {
    const { main, more } = pickCards(answers("lainnya", ["dine_in"], "large"), mods);
    expect(keys(main)).not.toContain("insights.daily_tally");
    expect(keys(more)).toContain("insights.daily_tally");
  });

  test("an unknown server module becomes a generic card in the more list", () => {
    const extra = {
      key: "future.thing",
      name: "Hal Baru",
      description: "Satu baris",
      depends_on: [],
      active: false,
    };
    const { main, more } = pickCards(answers("kafe"), serverModules([], [extra]));
    const card = more.find((c) => c.key === "future.thing");
    expect(card?.generic).toBe(true);
    expect(card?.name).toBe("Hal Baru");
    expect(card?.setup.illustration).toBe("module-generic");
    expect(card?.preselected).toBe(false);
    expect(keys(main)).not.toContain("future.thing");
  });

  test("an active module is marked and never preselected", () => {
    const { main } = pickCards(answers("kafe", ["dine_in"]), serverModules(["fnb.tables"]));
    const c = main.find((x) => x.key === "fnb.tables");
    expect(c?.active).toBe(true);
    expect(c?.preselected).toBe(false);
  });

  test("qr order card depends on tables (merged from server and entry)", () => {
    const { main, more } = pickCards(answers("kafe", ["dine_in"]), mods);
    expect([...main, ...more].find((c) => c.key === "fnb.qr_order")?.dependsOn).toEqual(["fnb.tables"]);
  });
});

describe("setModuleAnswer", () => {
  test("lowering tables to later also lowers QR order", () => {
    let a = answers("kafe", ["dine_in"]);
    a = setModuleAnswer(a, "fnb.tables", "yes", mods);
    a = setModuleAnswer(a, "fnb.qr_order", "yes", mods);
    expect(a.modules["fnb.qr_order"]?.answer).toBe("yes");
    a = setModuleAnswer(a, "fnb.tables", "later", mods);
    expect(a.modules["fnb.tables"]?.answer).toBe("later");
    expect(a.modules["fnb.qr_order"]?.answer).toBe("later");
  });

  test("yes keeps the default inputs of the card", () => {
    const a = setModuleAnswer(answers("kafe", ["dine_in"]), "fnb.tables", "yes", mods);
    expect(a.modules["fnb.tables"]?.inputs).toEqual({ count: 10 });
  });
});
