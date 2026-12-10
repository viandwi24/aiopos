import { describe, expect, test } from "bun:test";
import { refusalKept } from "./result.js";

describe("refusalKept: does the server keep this answer under the Idempotency-Key", () => {
  test("a refusal about the input is kept: the next try with changed input needs a new key", () => {
    for (const status of [400, 404, 409, 422]) expect(refusalKept({ status, code: "x" })).toBe(true);
  });

  test("401, 403 and 429 are not kept", () => {
    for (const status of [401, 403, 429]) expect(refusalKept({ status, code: "x" })).toBe(false);
  });

  test("a 409 saying the first try is still running keeps the key", () => {
    expect(refusalKept({ status: 409, code: "idempotency_in_progress" })).toBe(false);
  });

  test("a dropped connection (status 0) or a 5xx keeps the key: the first try may have gone through", () => {
    for (const status of [0, 500, 502, 503]) expect(refusalKept({ status, code: "x" })).toBe(false);
  });
});

describe("problemOf: field errors of a 422", () => {
  test("named fields are kept for the form, odd entries dropped", async () => {
    const { problemOf } = await import("./result.js");
    const problem = problemOf({
      error: {
        code: "validation_failed",
        errors: [{ field: "outlet.code", code: "invalid", message: "Kode salah." }, { code: "x" }, null],
      },
      response: new Response(null, { status: 422 }),
    });
    expect(problem).toEqual({
      status: 422,
      code: "validation_failed",
      fields: [{ field: "outlet.code", code: "invalid", message: "Kode salah." }],
    });
  });
});
