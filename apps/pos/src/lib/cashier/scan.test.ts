import { describe, expect, test } from "bun:test";
import { attachScanner, ScanDetector } from "./scan";

/** Types `text` with `gap` ms between keys, then Enter after the same gap. */
function type(d: ScanDetector, text: string, start: number, gap: number): string | null {
  let t = start;
  for (const ch of text) {
    d.key(ch, t);
    t += gap;
  }
  return d.key("Enter", t);
}

describe("ScanDetector", () => {
  test("a fast burst ended by Enter is a scan", () => {
    expect(type(new ScanDetector(), "8991234", 1000, 10)).toBe("8991234");
  });

  test("a person typing slowly is not a scan", () => {
    expect(type(new ScanDetector(), "nasi", 1000, 250)).toBeNull();
  });

  test("Enter alone is not a scan", () => {
    expect(new ScanDetector().key("Enter", 5)).toBeNull();
  });

  test("a single character is too short", () => {
    expect(type(new ScanDetector(), "a", 1000, 10)).toBeNull();
  });

  test("Shift and other named keys do not break a scan", () => {
    const d = new ScanDetector();
    d.key("A", 1000);
    d.key("Shift", 1005);
    d.key("b", 1010);
    expect(d.key("Enter", 1020)).toBe("Ab");
  });

  test("slow typing before a burst does not leak into the code", () => {
    const d = new ScanDetector();
    d.key("x", 100);
    d.key("y", 900);
    expect(type(d, "RT-01", 5000, 5)).toBe("RT-01");
  });

  test("two scans in a row are separate", () => {
    const d = new ScanDetector();
    expect(type(d, "111", 1000, 5)).toBe("111");
    expect(type(d, "222", 2000, 5)).toBe("222");
  });

  test("Enter after a long pause is not a scan", () => {
    const d = new ScanDetector();
    d.key("1", 1000);
    d.key("2", 1005);
    expect(d.key("Enter", 3000)).toBeNull();
  });
});

describe("attachScanner", () => {
  function fire(target: EventTarget, key: string, extra: object = {}) {
    const ev = Object.assign(new Event("keydown", { cancelable: true }), { key }, extra);
    target.dispatchEvent(ev);
    return ev;
  }

  test("reports the code and stops Enter from doing anything else", () => {
    const target = new EventTarget();
    const codes: string[] = [];
    let t = 0;
    attachScanner(target, (c) => codes.push(c), { now: () => (t += 5) });
    for (const ch of "ABC") fire(target, ch);
    const enter = fire(target, "Enter");
    expect(codes).toEqual(["ABC"]);
    expect(enter.defaultPrevented).toBe(true);
  });

  test("ignores keys while disabled and when a modifier is held", () => {
    const target = new EventTarget();
    const codes: string[] = [];
    let on = false;
    let t = 0;
    attachScanner(target, (c) => codes.push(c), { now: () => (t += 5), enabled: () => on });
    for (const ch of "ABC") fire(target, ch);
    fire(target, "Enter");
    on = true;
    for (const ch of "ABC") fire(target, ch, { ctrlKey: true });
    fire(target, "Enter");
    expect(codes).toEqual([]);
  });

  test("stops listening after detach", () => {
    const target = new EventTarget();
    const codes: string[] = [];
    let t = 0;
    const detach = attachScanner(target, (c) => codes.push(c), { now: () => (t += 5) });
    detach();
    for (const ch of "ABC") fire(target, ch);
    fire(target, "Enter");
    expect(codes).toEqual([]);
  });
});
