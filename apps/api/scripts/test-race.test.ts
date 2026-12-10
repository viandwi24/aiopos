import { describe, expect, test } from "bun:test";
import { pickCompiler, raceArgs } from "./test-race";

describe("raceArgs", () => {
  test("defaults to one run, race detector and integration tag", () => {
    expect(raceArgs(undefined, [])).toEqual([
      "test",
      "-race",
      "-tags=integration",
      "-count=1",
      "-timeout",
      "25m",
      "./...",
    ]);
  });
  test("RACE_COUNT sets -count; junk falls back to 1", () => {
    expect(raceArgs("3", [])).toContain("-count=3");
    expect(raceArgs("0", [])).toContain("-count=1");
    expect(raceArgs("3; rm", [])).toContain("-count=1");
  });
  test("extra arguments come before the package pattern", () => {
    const a = raceArgs("1", ["-run", "Shift"]);
    expect(a.slice(-3)).toEqual(["-run", "Shift", "./..."]);
  });
});

describe("pickCompiler", () => {
  test("CC from the environment wins", () => {
    expect(pickCompiler("/opt/zigcc", () => false)).toBe("/opt/zigcc");
  });
  test("falls back to gcc, then cc, else nothing", () => {
    expect(pickCompiler(undefined, (n) => n === "gcc")).toBe("gcc");
    expect(pickCompiler("", (n) => n === "cc")).toBe("cc");
    expect(pickCompiler(undefined, () => false)).toBeUndefined();
  });
});
