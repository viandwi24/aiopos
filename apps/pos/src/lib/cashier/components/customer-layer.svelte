<script lang="ts">
// Customers and kasbon around the sale screen (US-110, US-112): the customer list (pick for the order, or browse
// from the menu) and "Bayar kasbon" with its slip. The page opens it through `openPick()` and `openBrowse()`.
import { localDay } from "../customers";
import type { CashierEngine, CashierState } from "../engine";
import type { PrintService } from "../print/printing";
import { paperOf } from "../print/receipt";
import Lazy from "./lazy.svelte";
import type { RepayAnswer } from "./repay-dialog.svelte";

interface Props {
  engine: CashierEngine;
  s: CashierState;
  print: PrintService | null;
}

let { engine, s, print }: Props = $props();

let open = $state(false);
let picking = $state(false);
let adding = $state(false);
let repayingId = $state<string | null>(null);

const today = $derived(localDay(new Date(), s.settings?.timezone ?? "Asia/Jakarta"));
const repaying = $derived(s.customers.find((c) => c.id === repayingId) ?? null);

/** Choose the customer of the order (cart, or kasbon on the pay screen). */
export function openPick(add = false): void {
  picking = true;
  adding = add;
  open = true;
}

/** True while a customer or repayment dialog is up (the scanner then leaves the cart alone). */
export function isOpen(): boolean {
  return open || repayingId !== null;
}

/** The customer list from the menu: kasbon and "Bayar kasbon". */
export function openBrowse(): void {
  picking = s.pay.step === "closed";
  adding = false;
  open = true;
}

async function repay(input: Parameters<CashierEngine["repayKasbon"]>[0]): Promise<RepayAnswer> {
  const r = await engine.repayKasbon(input);
  if (!r.ok) return r;
  let printed = true;
  const id = r.repayment.payload.payments[0]?.id ?? "";
  // Cash goes into the drawer: open it once, like a cash sale (CORE-16); other methods leave it shut.
  if (input.kind === "cash" && print) await print.openDrawer(`repay:${id}`);
  if (r.receipt && print && s.settings) {
    printed = await print.printSlip(`repay:${id}`, id, r.receipt, paperOf(s.settings));
  }
  return {
    ok: true,
    amount: input.amount,
    change: r.repayment.change,
    left: r.repayment.outstandingAfter,
    printed,
  };
}
</script>

<Lazy
  load={() => import("./customer-dialog.svelte")}
  when={open}
  props={{
    get open() {
      return open;
    },
    set open(v) {
      open = v;
    },
    customers: s.customers,
    kasbon: s.kasbon,
    selectedId: s.cart?.customer?.id ?? null,
    today,
    adding,
    onpick: picking ? (c) => engine.setCustomer(c) : undefined,
    oncreate: (input) => engine.createCustomer(input),
    onrepay: (c) => (repayingId = c.id),
  }}
/>
<Lazy
  load={() => import("./repay-dialog.svelte")}
  when={repayingId !== null}
  props={{
    customer: repaying,
    kasbon: repaying ? s.kasbon.filter((k) => k.customer_id === repaying.id) : [],
    methods: s.paymentMethods,
    onrepay: repay,
    onclose: () => (repayingId = null),
  }}
/>
