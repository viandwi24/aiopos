import type { Server } from "node:http";
import { expect, test } from "@playwright/test";
import { startServer } from "./server";

const PORT = 4181;
const ORDERS = 500;
const BUDGET_MS = 50;

let server: Server;
test.beforeAll(async () => {
  server = await startServer(PORT);
});
test.afterAll(() => {
  server.close();
});

function percentile(sorted: number[], p: number): number {
  return sorted[Math.min(sorted.length - 1, Math.ceil((p / 100) * sorted.length) - 1)] ?? 0;
}

type Harness = { benchmark(n: string, c: number, d?: IDBTransactionDurability): Promise<number[]> };

// `strict` is the store's default (the commit waits for the disk); `relaxed` is shown for comparison.
for (const durability of ["strict", "relaxed"] as const) {
  test(`${ORDERS} orders (order + 5 lines + payment + mutation each), durability ${durability}: under ${BUDGET_MS} ms per order`, async ({
    page,
  }) => {
    await page.goto(`http://127.0.0.1:${PORT}/`);
    const timings = await page.evaluate(
      ([name, n, d]) =>
        (window as unknown as { harness: Harness }).harness.benchmark(
          name as string,
          n as number,
          d as IDBTransactionDurability,
        ),
      [`bench-${durability}-${Date.now()}`, ORDERS, durability],
    );
    const sorted = [...timings].sort((a, b) => a - b);
    const total = timings.reduce((s, t) => s + t, 0);
    const row = {
      durability,
      orders: timings.length,
      total_ms: Math.round(total),
      mean_ms: +(total / timings.length).toFixed(2),
      median_ms: +percentile(sorted, 50).toFixed(2),
      p95_ms: +percentile(sorted, 95).toFixed(2),
      p99_ms: +percentile(sorted, 99).toFixed(2),
      max_ms: +(sorted.at(-1) ?? 0).toFixed(2),
    };
    process.stdout.write(`BENCH ${JSON.stringify(row)}\n`);
    expect(timings).toHaveLength(ORDERS);
    expect(row.mean_ms).toBeLessThan(BUDGET_MS);
    expect(row.p95_ms).toBeLessThan(BUDGET_MS);
  });
}
