<script lang="ts">
// The guest's order before it is sent: lines with quantity, a name and a note (both optional), the subtotal and
// "Kirim pesanan". Nothing else about the guest is asked.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@pos/ui/ui/dialog";
import { Input } from "@pos/ui/ui/input";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { type CartLine, MAX_NAME, MAX_ORDER_NOTE, MAX_QTY_PER_LINE, setQty, subtotal } from "./cart.js";

let {
  open = $bindable(false),
  lines = $bindable(),
  name = $bindable(),
  note = $bindable(),
  table,
  busy,
  problem,
  payNow = false,
  onsend,
}: {
  open: boolean;
  lines: CartLine[];
  name: string;
  note: string;
  table: string;
  busy: boolean;
  problem: string | null;
  /** The guest pays by QRIS on the next screen (pay mode "now"). */
  payNow?: boolean;
  onsend: () => void;
} = $props();

const m = messages.qrOrder.cart;
const lineTotal = (l: CartLine) => subtotal([l]);
</script>

<Dialog bind:open>
  <DialogContent class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-md" data-testid="qr-cart">
    <DialogHeader>
      <DialogTitle>{m.title}</DialogTitle>
      <DialogDescription>{fill(m.table, { table })}</DialogDescription>
    </DialogHeader>

    <ul class="grid gap-2">
      {#each lines as l (l.key)}
        <li class="grid gap-1 rounded-lg border border-border p-3" data-testid="qr-cart-line">
          <div class="flex items-start justify-between gap-3">
            <div class="grid min-w-0 gap-0.5">
              <span class="text-[15px] font-medium">{l.product_name}{l.variant_name ? ` · ${l.variant_name}` : ""}</span>
              {#if l.modifier_names.length > 0}<span class="text-[13px] text-foreground-2">{l.modifier_names.join(", ")}</span>{/if}
              {#if l.note}<span class="text-[13px] text-foreground-2">“{l.note}”</span>{/if}
            </div>
            <span class="num text-[15px] font-semibold">{formatIDR(lineTotal(l))}</span>
          </div>
          <div class="flex items-center justify-between">
            <Button type="button" variant="ghost" size="sm" onclick={() => (lines = setQty(lines, l.key, 0))}>{m.remove}</Button>
            <div class="flex items-center gap-2">
              <Button type="button" variant="outline" class="size-10" aria-label={messages.qrOrder.item.minus} onclick={() => (lines = setQty(lines, l.key, l.qty - 1))}>−</Button>
              <span class="num w-6 text-center text-[16px] font-semibold">{l.qty}</span>
              <Button type="button" variant="outline" class="size-10" aria-label={messages.qrOrder.item.plus} disabled={l.qty >= MAX_QTY_PER_LINE} onclick={() => (lines = setQty(lines, l.key, l.qty + 1))}>+</Button>
            </div>
          </div>
        </li>
      {/each}
    </ul>

    <label class="grid gap-1 text-[13px] font-semibold">{m.nameLabel}
      <Input bind:value={name} maxlength={MAX_NAME} placeholder={m.namePlaceholder} autocomplete="off" data-testid="qr-name" />
    </label>
    <label class="grid gap-1 text-[13px] font-semibold">{m.noteLabel}
      <Input bind:value={note} maxlength={MAX_ORDER_NOTE} autocomplete="off" data-testid="qr-note" />
    </label>

    <div class="flex items-center justify-between border-t border-border pt-3">
      <span class="text-[14px] font-semibold">{m.subtotal}</span>
      <span class="num text-[18px] font-semibold" data-testid="qr-subtotal">{formatIDR(subtotal(lines))}</span>
    </div>
    <p class="text-[12px] text-muted-foreground">{payNow ? m.taxNoteNow : m.taxNote}</p>

    {#if problem}<Alert variant="destructive" role="alert" data-testid="qr-problem"><AlertDescription>{problem}</AlertDescription></Alert>{/if}

    <DialogFooter class="grid gap-2 sm:grid-cols-1">
      <Button type="button" class="h-12 w-full text-[15px]" disabled={busy || lines.length === 0} onclick={onsend} data-testid="qr-send">{busy ? m.sending : payNow ? m.sendNow : m.send}</Button>
      <Button type="button" variant="ghost" class="h-11 w-full" onclick={() => (open = false)}>{m.back}</Button>
    </DialogFooter>
  </DialogContent>
</Dialog>
