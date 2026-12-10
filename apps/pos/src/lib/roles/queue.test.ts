import { describe, expect, test } from "bun:test";
import { afterPoll, EMPTY_BOARD, QUEUE_START, queueMutation, queueNumber, sorted, standing } from "./queue";

describe("queueNumber (the server's rule, same vectors as Go)", () => {
  test.each([
    ["KMG-K1-261206-0042", "K1-0042"],
    ["ABC-K12-270101-0007", "K12-0007"],
    ["K1-0042", "K1-0042"],
    ["", ""],
  ])("%s", (n, want) => expect(queueNumber(n)).toBe(want));
});

const e = (number: string, since: string) => ({ number, since });

describe("standing", () => {
  const board = { preparing: [e("K1-0001", "t1")], ready: [e("K1-0002", "t2")] };
  test("preparing, ready, or not on the board", () => {
    expect(standing(board, "KMG-K1-261206-0001")).toBe("preparing");
    expect(standing(board, "KMG-K1-261206-0002")).toBe("ready");
    expect(standing(board, "KMG-K1-261206-0003")).toBeNull();
    expect(standing(null, "KMG-K1-261206-0001")).toBeNull();
  });
});

describe("the screen's board", () => {
  test("oldest first", () => {
    const s = sorted({
      preparing: [e("K1-0003", "2026-12-08T10:03:00Z"), e("K1-0001", "2026-12-08T10:01:00Z")],
      ready: [],
    });
    expect(s.preparing.map((x) => x.number)).toEqual(["K1-0001", "K1-0003"]);
  });
  test("a failed poll keeps the last board and marks it stale", () => {
    const ok = afterPoll(QUEUE_START, { preparing: [e("K1-0001", "t")], ready: [] }, 100);
    expect(ok).toMatchObject({ stale: false, at: 100 });
    const failed = afterPoll(ok, null, 200);
    expect(failed.board.preparing).toHaveLength(1);
    expect(failed).toMatchObject({ stale: true, at: 100 });
    expect(afterPoll(failed, EMPTY_BOARD, 300).stale).toBe(false);
  });
});

test("queue.update is a new event with the order and the status", () => {
  expect(queueMutation("o1", "ready", "m1", "e1")).toEqual({
    type: "queue.update",
    actor_id: "m1",
    payload: { event_id: "e1", order_id: "o1", status: "ready" },
  });
});
