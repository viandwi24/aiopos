import { expect, test } from "bun:test";
import { countdown } from "./format";

test("countdown shows minutes and seconds and rounds up", () => {
  expect(countdown(300_000)).toBe("5:00");
  expect(countdown(272_100)).toBe("4:33");
  expect(countdown(1)).toBe("0:01");
  expect(countdown(0)).toBe("0:00");
  expect(countdown(-5_000)).toBe("0:00");
});
