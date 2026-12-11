import { describe, expect, test } from "bun:test";
import type {
  CreateIntent,
  IntentApi,
  IntentResult,
  IntentStatus,
  PaymentIntent,
} from "../api/payment-intents";
import { QRIS_EXPIRY_GRACE_MS, type QrisCaptured, QrisFlow } from "./qris";

const T0 = Date.parse("2026-06-01T10:00:00Z");

function intent(over: Partial<PaymentIntent> = {}): PaymentIntent {
  return {
    id: "i-1",
    order_id: "o-1",
    method_code: "qris",
    amount: 50_000,
    status: "pending",
    qr_payload: "000201010212",
    expires_at: new Date(T0 + 15 * 60_000).toISOString(),
    captured_amount: null,
    ...over,
  };
}

class FakeApi implements IntentApi {
  created: CreateIntent[] = [];
  gets = 0;
  cancels: string[] = [];
  createAnswer: IntentResult = { ok: true, intent: intent() };
  status: IntentStatus = "pending";
  capturedAmount: number | null = null;
  getOffline = false;
  async create(input: CreateIntent) {
    this.created.push(input);
    return this.createAnswer;
  }
  async get(): Promise<IntentResult> {
    this.gets++;
    if (this.getOffline) return { ok: false, reason: "offline" };
    return { ok: true, intent: intent({ status: this.status, captured_amount: this.capturedAmount }) };
  }
  renews = 0;
  renewAnswer: IntentResult | null = null;
  async renew(): Promise<IntentResult> {
    this.renews++;
    return (
      this.renewAnswer ?? {
        ok: true,
        intent: intent({
          qr_payload: "renewed-qr",
          qr_expires_at: new Date(T0 + 7 * 60_000 + this.renews * 120_000).toISOString(),
        }),
      }
    );
  }
  async cancel(id: string): Promise<IntentResult> {
    this.cancels.push(id);
    return {
      ok: true,
      intent: intent({
        status: this.status === "captured" ? "captured" : "cancelled",
        captured_amount: this.capturedAmount,
      }),
    };
  }
}

function setup(api = new FakeApi()) {
  let now = T0;
  let tick: (() => void) | null = null;
  let n = 0;
  const flow = new QrisFlow({
    api,
    target: async () => ({ order_id: "o-1", actor_id: "m-1" }),
    id: () => `id-${++n}`,
    now: () => now,
    every: (fn) => {
      tick = fn;
      return () => {
        tick = null;
      };
    },
  });
  const advance = async (ms: number) => {
    for (let i = 0; i < ms / 1000; i++) {
      now += 1000;
      tick?.();
      await Promise.resolve();
    }
    await new Promise((r) => setTimeout(r, 0));
  };
  return { api, flow, advance, ticking: () => tick !== null };
}

const flush = () => new Promise((r) => setTimeout(r, 0));

describe("QrisFlow", () => {
  test("create sends the id, order, amount and cashier, then waits with a countdown", async () => {
    const { api, flow } = setup();
    await flow.start({ method_code: "qris", amount: 50_000 }, () => {});
    expect(api.created).toEqual([
      { id: "id-1", order_id: "o-1", method_code: "qris", amount: 50_000, actor_id: "m-1" },
    ]);
    expect(flow.state).toMatchObject({ step: "pending", secondsLeft: 900 });
  });

  test("stream event reads the bill; captured hands over captured_amount, not the amount asked", async () => {
    const { api, flow } = setup();
    const got: QrisCaptured[] = [];
    await flow.start({ method_code: "qris", amount: 50_000 }, (c) => got.push(c));
    api.status = "captured";
    api.capturedAmount = 49_000;
    flow.onStreamEvent({ event: "payment_intent.status", data: { intent_id: "i-1", status: "captured" } });
    await flush();
    expect(got).toEqual([{ intent_id: "i-1", amount: 49_000 }]);
    expect(flow.state).toMatchObject({ step: "captured", amount: 49_000 });
  });

  test("an event for another bill, or another event, is ignored", async () => {
    const { api, flow } = setup();
    await flow.start({ method_code: "qris", amount: 50_000 }, () => {});
    flow.onStreamEvent({ event: "payment_intent.status", data: { intent_id: "other", status: "captured" } });
    flow.onStreamEvent({ event: "change", data: { intent_id: "i-1" } });
    await flush();
    expect(api.gets).toBe(0);
  });

  test("without a stream event the bill is polled every 3 seconds", async () => {
    const { api, flow, advance } = setup();
    const got: QrisCaptured[] = [];
    await flow.start({ method_code: "qris", amount: 50_000 }, (c) => got.push(c));
    await advance(3_000);
    expect(api.gets).toBe(1);
    api.status = "captured";
    api.capturedAmount = 50_000;
    await advance(3_000);
    expect(api.gets).toBe(2);
    expect(got).toEqual([{ intent_id: "i-1", amount: 50_000 }]);
  });

  test("polling that gets no answer keeps waiting", async () => {
    const { api, flow, advance } = setup();
    await flow.start({ method_code: "qris", amount: 50_000 }, () => {});
    api.getOffline = true;
    await advance(9_000);
    expect(flow.state.step).toBe("pending");
  });

  test("expired answer ends the wait with a reason", async () => {
    const { api, flow, advance } = setup();
    await flow.start({ method_code: "qris", amount: 50_000 }, () => {});
    api.status = "expired";
    await advance(3_000);
    expect(flow.state).toEqual({ step: "failed", reason: "expired" });
  });

  test("a bill the server still calls pending long after expires_at counts as expired", async () => {
    const { flow, advance } = setup();
    await flow.start({ method_code: "qris", amount: 50_000 }, () => {});
    await advance(15 * 60_000 + QRIS_EXPIRY_GRACE_MS + 3_000);
    expect(flow.state).toEqual({ step: "failed", reason: "expired" });
  });

  test("Batal cancels on the server and goes back to the start", async () => {
    const { api, flow, ticking } = setup();
    await flow.start({ method_code: "qris", amount: 50_000 }, () => {});
    await flow.cancel();
    expect(api.cancels).toEqual(["i-1"]);
    expect(flow.state).toEqual({ step: "idle" });
    expect(ticking()).toBe(false);
  });

  test("Batal when the customer already paid keeps the payment", async () => {
    const { api, flow } = setup();
    const got: QrisCaptured[] = [];
    await flow.start({ method_code: "qris", amount: 50_000 }, (c) => got.push(c));
    api.status = "captured";
    api.capturedAmount = 50_000;
    await flow.cancel();
    expect(got).toEqual([{ intent_id: "i-1", amount: 50_000 }]);
    expect(flow.state.step).toBe("captured");
  });

  test("failures are named and the retry makes a new bill", async () => {
    const { api, flow } = setup();
    api.createAnswer = { ok: false, reason: "unavailable" };
    await flow.start({ method_code: "qris", amount: 50_000 }, () => {});
    expect(flow.state).toEqual({ step: "failed", reason: "unavailable" });
    api.createAnswer = { ok: true, intent: intent() };
    await flow.start({ method_code: "qris", amount: 50_000 }, () => {});
    expect(api.created.map((c) => c.id)).toEqual(["id-1", "id-2"]);
    expect(flow.state.step).toBe("pending");
  });

  test("a create that got no answer is resent with the same id", async () => {
    const { api, flow } = setup();
    api.createAnswer = { ok: false, reason: "offline" };
    await flow.start({ method_code: "qris", amount: 50_000 }, () => {});
    await flow.start({ method_code: "qris", amount: 50_000 }, () => {});
    expect(api.created.map((c) => c.id)).toEqual(["id-1", "id-1"]);
  });

  test("reset while waiting cancels the bill (the screen was closed)", async () => {
    const { api, flow } = setup();
    await flow.start({ method_code: "qris", amount: 50_000 }, () => {});
    flow.reset();
    await flush();
    expect(api.cancels).toEqual(["i-1"]);
  });

  test("an amount that is not a positive whole number never reaches the server", async () => {
    const { api, flow } = setup();
    await flow.start({ method_code: "qris", amount: 0 }, () => {});
    await flow.start({ method_code: "qris", amount: 1.5 }, () => {});
    expect(api.created).toEqual([]);
    expect(flow.state.step).toBe("failed");
  });

  test("the countdown follows qr_expires_at, the sale window stays on expires_at", async () => {
    const api = new FakeApi();
    api.createAnswer = { ok: true, intent: intent({ qr_expires_at: new Date(T0 + 120_000).toISOString() }) };
    const { flow, advance } = setup(api);
    await flow.start({ method_code: "qris", amount: 50_000 }, () => {});
    expect(flow.state).toMatchObject({ secondsLeft: 900, qrSecondsLeft: 120, qrExpired: false });
    await advance(121_000);
    expect(flow.state).toMatchObject({
      step: "pending",
      secondsLeft: 779,
      qrSecondsLeft: 0,
      qrExpired: true,
    });
  });

  test("without qr_expires_at the QR counts down with the bill and is never 'expired' early", async () => {
    const { flow } = setup();
    await flow.start({ method_code: "qris", amount: 50_000 }, () => {});
    expect(flow.state).toMatchObject({ secondsLeft: 900, qrSecondsLeft: 900, qrExpired: false });
  });

  test("renew swaps in the new QR and expiry on the same bill, then the payment is still taken", async () => {
    const api = new FakeApi();
    api.createAnswer = { ok: true, intent: intent({ qr_expires_at: new Date(T0 + 120_000).toISOString() }) };
    const { flow, advance } = setup(api);
    const got: QrisCaptured[] = [];
    await flow.start({ method_code: "qris", amount: 50_000 }, (c) => got.push(c));
    await advance(121_000);
    await flow.renew();
    expect(api.renews).toBe(1);
    const s = flow.state;
    expect(s.step === "pending" && s.intent.qr_payload).toBe("renewed-qr");
    expect(s).toMatchObject({ qrExpired: false, renew: "idle", secondsLeft: 779 });
    api.status = "captured";
    api.capturedAmount = 50_000;
    await advance(3_000);
    expect(got).toEqual([{ intent_id: "i-1", amount: 50_000 }]);
  });

  test("a renew that gets no answer keeps the button and says it failed", async () => {
    const api = new FakeApi();
    api.createAnswer = { ok: true, intent: intent({ qr_expires_at: new Date(T0 + 60_000).toISOString() }) };
    api.renewAnswer = { ok: false, reason: "offline" };
    const { flow, advance } = setup(api);
    await flow.start({ method_code: "qris", amount: 50_000 }, () => {});
    await advance(61_000);
    await flow.renew();
    expect(flow.state).toMatchObject({ step: "pending", qrExpired: true, renew: "failed" });
  });

  test("a renew answered with a paid bill settles it", async () => {
    const api = new FakeApi();
    api.createAnswer = { ok: true, intent: intent({ qr_expires_at: new Date(T0 + 60_000).toISOString() }) };
    api.renewAnswer = { ok: true, intent: intent({ status: "captured", captured_amount: 50_000 }) };
    const { flow, advance } = setup(api);
    const got: QrisCaptured[] = [];
    await flow.start({ method_code: "qris", amount: 50_000 }, (c) => got.push(c));
    await advance(61_000);
    await flow.renew();
    expect(got).toEqual([{ intent_id: "i-1", amount: 50_000 }]);
  });

  test("renew does nothing when no bill waits", async () => {
    const { api, flow } = setup();
    await flow.renew();
    expect(api.renews).toBe(0);
  });
});
