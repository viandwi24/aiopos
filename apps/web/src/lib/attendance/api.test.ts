import { describe, expect, test } from "bun:test";
import {
  dayOfInstant,
  hoursText,
  localToIso,
  mondayOf,
  monthRange,
  shiftDay,
  timeInput,
  weekDays,
  weekdayShort,
} from "./api.js";

describe("attendance dates", () => {
  test("mondayOf finds the Monday of any day of the week", () => {
    expect(mondayOf("2026-12-07")).toBe("2026-12-07"); // a Monday
    expect(mondayOf("2026-12-09")).toBe("2026-12-07");
    expect(mondayOf("2026-12-13")).toBe("2026-12-07"); // Sunday belongs to the week before it
    expect(mondayOf("2026-12-14")).toBe("2026-12-14");
  });
  test("shiftDay crosses months and years", () => {
    expect(shiftDay("2026-12-31", 1)).toBe("2027-01-01");
    expect(shiftDay("2026-03-01", -1)).toBe("2026-02-28");
  });
  test("weekDays lists seven days from Monday", () => {
    const d = weekDays("2026-12-28");
    expect(d).toHaveLength(7);
    expect(d[0]).toBe("2026-12-28");
    expect(d[6]).toBe("2027-01-03");
  });
  test("weekdayShort and monthRange", () => {
    expect(weekdayShort("2026-12-07")).toBe("Sen 7");
    expect(monthRange("2026-12-09")).toEqual({ from: "2026-12-01", to: "2026-12-31" });
    expect(monthRange("2026-03-15", 1)).toEqual({ from: "2026-02-01", to: "2026-02-28" });
    expect(monthRange("2026-01-15", 1)).toEqual({ from: "2025-12-01", to: "2025-12-31" });
  });
  test("hoursText", () => {
    expect(hoursText(0)).toBe("0 j 00 mnt");
    expect(hoursText(412)).toBe("6 j 52 mnt");
    expect(hoursText(-5)).toBe("0 j 00 mnt");
  });
});

describe("attendance local times", () => {
  test("a Jakarta wall time is seven hours before UTC", () => {
    expect(localToIso("2026-12-07", "08:05", "Asia/Jakarta")).toBe("2026-12-07T01:05:00.000Z");
    expect(localToIso("2026-12-07", "02:00", "Asia/Jakarta")).toBe("2026-12-06T19:00:00.000Z");
    expect(localToIso("2026-12-07", "08:05", "Asia/Makassar")).toBe("2026-12-07T00:05:00.000Z");
  });
  test("and back", () => {
    expect(timeInput("2026-12-07T01:05:00.000Z", "Asia/Jakarta")).toBe("08:05");
    expect(dayOfInstant("2026-12-06T19:00:00.000Z", "Asia/Jakarta")).toBe("2026-12-07");
  });
});
