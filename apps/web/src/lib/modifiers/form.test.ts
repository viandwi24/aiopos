import { describe, expect, test } from "bun:test";
import { modifierProblemText } from "./errors.js";
import {
  attachable,
  attachedGroups,
  createBody,
  draftOf,
  editPlan,
  emptyDraft,
  hasErrors,
  type ModifierGroup,
  move,
  planIsEmpty,
  ruleLabel,
  sameOrder,
  validate,
} from "./form.js";

function group(over: Partial<ModifierGroup> = {}): ModifierGroup {
  return {
    id: "g1",
    name: "Level gula",
    min_select: 1,
    max_select: 1,
    sort: 0,
    archived: false,
    updated_at: "2026-12-01T00:00:00Z",
    options: [
      { id: "o1", name: "Normal", price_delta: 0, sort: 0, archived: false },
      { id: "o2", name: "Extra", price_delta: 2000, sort: 1, archived: false },
    ],
    ...over,
  };
}

let n = 0;
const key = () => `k${++n}`;

describe("rule label", () => {
  test("required, optional and ranges", () => {
    expect(ruleLabel(1, 1)).toBe("Wajib pilih 1");
    expect(ruleLabel(1, 3)).toBe("Wajib pilih 1 sampai 3");
    expect(ruleLabel(0, 1)).toBe("Opsional, pilih satu");
    expect(ruleLabel(0, 4)).toBe("Opsional, maks. 4");
  });
});

describe("group form checks", () => {
  test("an empty new group needs a name; one blank option row is ignored", () => {
    const errors = validate(emptyDraft(key));
    expect(errors.name).toBeDefined();
    expect(Object.keys(errors.rows)).toEqual([]);
  });

  test("min above max, min above active options, bad numbers", () => {
    const d = draftOf(group());
    d.min = "3";
    d.max = "2";
    expect(validate(d).min).toContain("paling banyak");
    d.max = "5";
    expect(validate(d).min).toContain("(2)");
    d.min = "x";
    d.max = "0";
    const e = validate(d);
    expect(e.min).toBeDefined();
    expect(e.max).toBeDefined();
  });

  test("an archived option does not count as active", () => {
    const d = draftOf(group({ min_select: 2, max_select: 2 }));
    expect(hasErrors(validate(d))).toBe(false);
    d.options[1].archived = true;
    expect(validate(d).min).toBeDefined();
  });

  test("option prices are rupiah typed as text; decimals and negatives are refused", () => {
    const d = draftOf(group());
    d.options[0].price = "3.000";
    expect(hasErrors(validate(d))).toBe(false);
    d.options[0].price = "1,5";
    expect(validate(d).rows.o1?.price).toBeDefined();
    d.options[0].price = "-100";
    expect(validate(d).rows.o1?.price).toBeDefined();
  });
});

describe("requests", () => {
  test("create sends the group and its non-empty options with client ids", () => {
    const d = emptyDraft(key);
    d.name = " Topping ";
    d.options[0].name = "Keju";
    d.options[0].price = "3.000";
    d.options.push({ key: "blank", id: null, name: "", price: "0", archived: false });
    const body = createBody("g9", d);
    expect(body).toEqual({
      id: "g9",
      name: "Topping",
      min_select: 0,
      max_select: 1,
      sort: 0,
      options: [{ id: d.options[0].key, name: "Keju", price_delta: 3000 }],
    });
  });

  test("an edit adds new options, patches the group, then changed options with their new place", () => {
    const before = group();
    const d = draftOf(before);
    d.max = "2";
    d.options = [d.options[1], d.options[0]];
    d.options[0].price = "2.500";
    d.options.push({ key: "new1", id: null, name: "Less", price: "0", archived: false });
    const plan = editPlan(before, d);
    expect(plan.group).toEqual({ max_select: 2 });
    expect(plan.add).toEqual([{ id: "new1", name: "Less", price_delta: 0 }]);
    expect(plan.options).toEqual([
      { id: "o2", patch: { price_delta: 2500, sort: 0 } },
      { id: "o1", patch: { sort: 1 } },
    ]);
  });

  test("archiving an option is a patch, and no change is an empty plan", () => {
    const before = group();
    expect(planIsEmpty(editPlan(before, draftOf(before)))).toBe(true);
    const d = draftOf(before);
    d.options[1].archived = true;
    expect(editPlan(before, d).options).toEqual([{ id: "o2", patch: { archived: true } }]);
  });
});

describe("attaching groups to a product", () => {
  const groups = [group(), group({ id: "g2", name: "Topping" }), group({ id: "g3", archived: true })];

  test("archived and already attached groups are not offered", () => {
    expect(attachable(groups, ["g1"]).map((g) => g.id)).toEqual(["g2"]);
  });

  test("attached ids keep their order and drop unknown or archived groups", () => {
    expect(attachedGroups(groups, ["g2", "gx", "g3", "g1"]).map((g) => g.id)).toEqual(["g2", "g1"]);
  });

  test("moving up and down, and comparing orders", () => {
    expect(move(["a", "b", "c"], 2, -1)).toEqual(["a", "c", "b"]);
    expect(move(["a", "b", "c"], 0, -1)).toEqual(["a", "b", "c"]);
    expect(sameOrder(["a", "b"], ["a", "b"])).toBe(true);
    expect(sameOrder(["a", "b"], ["b", "a"])).toBe(false);
  });

  test("a stale product version reads as a conflict", () => {
    expect(modifierProblemText({ status: 412, code: "" })).toContain("diubah orang lain");
    expect(modifierProblemText({ status: 422, code: "modifier_min_exceeds_options" })).toContain(
      "opsi aktif",
    );
  });
});
