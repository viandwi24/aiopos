// Prints the sample receipt to the mock printer at both widths. Run: bun packages/ui/print/demo.ts
import { sampleReceipt } from "./fixtures";
import { MockPrinter } from "./mock-printer";
import { MemoryJobStore, PrintQueue } from "./print-queue";

for (const paper of [58, 80] as const) {
  const printer = new MockPrinter({ columns: paper === 58 ? 32 : 48 });
  const queue = new PrintQueue({ store: new MemoryJobStore(), transport: () => printer });
  await queue.planPayment({ orderId: "demo", tender: "cash", receipt: sampleReceipt, render: { paper } });
  await queue.drain();
  process.stdout.write(`--- ${paper} mm, drawer opened ${printer.drawerOpens}x ---\n${printer.preview}\n`);
}
