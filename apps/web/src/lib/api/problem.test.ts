import { describe, expect, test } from "bun:test";
import { messages } from "#lib";
import { problemSentence } from "./problem.js";

const e = messages.common.errors;

describe("problem sentences", () => {
  test("a screen's own code wins, then the shared statuses", () => {
    expect(problemSentence({ status: 409, code: "x_taken" }, { x_taken: "Sudah ada." })).toBe("Sudah ada.");
    expect(problemSentence({ status: 0, code: "network" })).toBe(e.network);
    expect(problemSentence({ status: 403, code: "forbidden" }, {}, { forbidden: "Tidak boleh." })).toBe(
      "Tidak boleh.",
    );
    expect(problemSentence({ status: 403, code: "outlet_out_of_scope" })).toBe(e.outlet_out_of_scope);
    expect(problemSentence({ status: 500, code: "" })).toBe(e.unknown);
  });

  test("a validation refusal carries the server's detail", () => {
    expect(problemSentence({ status: 422, code: "bad", detail: "nama kosong" })).toContain("nama kosong");
  });
});
