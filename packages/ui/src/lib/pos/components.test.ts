import { afterEach, describe, expect, test } from "bun:test";
import { flushSync, render } from "../../../test/mount";
import Field from "./field.svelte";
import Numpad from "./numpad.svelte";
import TouchButton from "./touch-button.svelte";

const cleanups: Array<() => void> = [];
afterEach(() => {
  for (const c of cleanups.splice(0)) c();
});
function mountIt(component: unknown, props: Record<string, unknown>) {
  const r = render(component, props);
  cleanups.push(r.cleanup);
  return r.target;
}

describe("Field", () => {
  test("label is tied to the input", () => {
    const t = mountIt(Field, { label: "Nama usaha" });
    const input = t.querySelector("input") as HTMLInputElement;
    const label = t.querySelector("label") as HTMLLabelElement;
    expect(label.textContent?.trim()).toBe("Nama usaha");
    expect(label.htmlFor).toBe(input.id);
    expect(input.id).not.toBe("");
  });
  test("hint is linked; an error replaces it and marks the input invalid", () => {
    const t = mountIt(Field, { label: "PIN", hint: "6 angka" });
    const input = t.querySelector("input") as HTMLInputElement;
    expect(t.querySelector("p")?.textContent).toBe("6 angka");
    expect(input.getAttribute("aria-describedby")).toBe(t.querySelector("p")?.id ?? "");
    expect(input.getAttribute("aria-invalid")).toBeNull();

    const t2 = mountIt(Field, { label: "PIN", hint: "6 angka", error: "PIN salah" });
    const input2 = t2.querySelector("input") as HTMLInputElement;
    expect(t2.querySelector("p")?.textContent?.trim()).toBe("PIN salah");
    expect(t2.querySelector("p")?.getAttribute("role")).toBe("alert");
    expect(input2.getAttribute("aria-invalid")).toBe("true");
  });
  test("required adds the word, touch size sets 48 px", () => {
    const t = mountIt(Field, { label: "HP", required: true, touch: true });
    expect(t.querySelector("label")?.textContent).toContain("wajib diisi");
    expect(t.querySelector("input")?.className).toContain("h-[48px]");
  });
});

describe("TouchButton", () => {
  test("heights: 48 / 56 / 72 px (not rem: the page root is 14 px)", () => {
    expect(mountIt(TouchButton, {}).querySelector("button")?.className).toContain("h-[48px]");
    expect(mountIt(TouchButton, { touch: "pay" }).querySelector("button")?.className).toContain("h-[56px]");
    expect(mountIt(TouchButton, { touch: "kiosk" }).querySelector("button")?.className).toContain("h-[72px]");
  });
});

describe("Numpad", () => {
  const key = (t: HTMLElement, k: string) => t.querySelector(`[data-key="${k}"]`) as HTMLButtonElement;

  test("buttons build the value and call onsubmit", () => {
    const state = { value: "", submitted: [] as string[] };
    const t = mountIt(Numpad, {
      get value() {
        return state.value;
      },
      set value(v: string) {
        state.value = v;
      },
      onsubmit: (d: string) => state.submitted.push(d),
    });
    key(t, "2").click();
    key(t, "5").click();
    key(t, "00").click();
    flushSync();
    expect(state.value).toBe("2500");
    key(t, "back").click();
    expect(state.value).toBe("250");
    key(t, "submit").click();
    expect(state.submitted).toEqual(["250"]);
  });

  test("the keyboard works too", () => {
    const state = { value: "" };
    const t = mountIt(Numpad, {
      get value() {
        return state.value;
      },
      set value(v: string) {
        state.value = v;
      },
    });
    const group = t.querySelector('[data-slot="numpad"]') as HTMLElement;
    for (const k of ["1", "2", "Backspace", "3"]) {
      group.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true }));
    }
    expect(state.value).toBe("13");
  });

  test("PIN mode has no 00, offers clear, and stops at 6", () => {
    const state = { value: "" };
    const t = mountIt(Numpad, {
      mode: "pin",
      get value() {
        return state.value;
      },
      set value(v: string) {
        state.value = v;
      },
    });
    expect(key(t, "00")).toBeNull();
    for (let i = 0; i < 8; i++) key(t, "1").click();
    expect(state.value).toBe("111111");
    key(t, "clear").click();
    expect(state.value).toBe("");
  });

  test("disabled blocks every key; the back key has a label", () => {
    const state = { value: "" };
    const t = mountIt(Numpad, {
      disabled: true,
      get value() {
        return state.value;
      },
      set value(v: string) {
        state.value = v;
      },
    });
    key(t, "5").click();
    expect(state.value).toBe("");
    expect(key(t, "back").getAttribute("aria-label")).toBe("Hapus satu angka");
  });
});
