<script lang="ts">
// Discount on a line or on the order (CORE-12): percent or rupiah, a reason, and the amount it takes off shown
// before it is set. Above the signed-in person's limit the caller asks for a supervisor PIN (approval dialog) and
// the reason becomes required (rule 4). The amount comes from `computeOrder` (previewAmount), never added here.
import { AmountPad, digitsToAmount, formatIDR, SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { fill, messages } from "#lib";
import {
  checkDiscount,
  type DiscountInput,
  MAX_REASON,
  parsePercent,
  percentText,
  presetInput,
  previewAmount,
  withinLimit,
} from "../discounts";
import type { DiscountResult } from "../engine";
import type { CartDiscount, DiscountPreset } from "../types";

const m = messages.kasir.discount;

interface Props {
  open: boolean;
  title: string;
  /** Line gross or order subtotal: what the discount is measured against. */
  base: number;
  /** The signed-in person's discount limit, basis points. */
  limitBp: number;
  current: CartDiscount | null;
  /** Ready-made discounts that fit this target (PAR-02); none = the dialog is as it always was. */
  presets?: DiscountPreset[];
  onapply: (input: DiscountInput) => Promise<DiscountResult>;
  onremove: () => void;
  onclose: () => void;
}

let { open, title, base, limitBp, current, presets = [], onapply, onremove, onclose }: Props = $props();

let kind = $state<"percent" | "amount">("percent");
let percent = $state("");
let digits = $state("");
let reason = $state("");
let busy = $state(false);
let error = $state<string | null>(null);
// The preset the cashier tapped (PAR-02). It only filled kind, value and reason; from here it is a typed discount.
let picked = $state<DiscountPreset | null>(null);

// Each opening starts from the discount already there, or empty.
$effect(() => {
  if (!open) return;
  kind = current?.kind ?? "percent";
  percent = current?.kind === "percent" ? percentText(current.value) : "";
  digits = current?.kind === "amount" ? String(current.value) : "";
  reason = current?.reason ?? "";
  picked = null;
  error = null;
  busy = false;
});

function pick(p: DiscountPreset): void {
  picked = p;
  kind = p.kind;
  percent = p.kind === "percent" ? percentText(p.value) : "";
  digits = p.kind === "amount" ? String(p.value) : "";
  reason = presetInput(p).reason;
  error = null;
}

const value = $derived(kind === "percent" ? (parsePercent(percent) ?? 0) : digitsToAmount(digits));
// A preset's reason stays only while kind and value are still the preset's: edited by hand, it is a manual discount.
const presetActive = $derived(picked !== null && picked.kind === kind && picked.value === value);
const presetReason = $derived(picked ? presetInput(picked).reason : null);
const input = $derived<DiscountInput>({
  kind,
  value,
  reason: !presetActive && presetReason !== null && reason === presetReason ? "" : reason,
});
const needsApproval = $derived(value > 0 && !withinLimit(input, base, limitBp));
const problem = $derived(value > 0 ? checkDiscount(input, base, false) : "value");
const cut = $derived(previewAmount(input, base));
const kinds = $derived([
  { value: "percent" as const, label: m.percent },
  { value: "amount" as const, label: m.amount },
]);

async function apply(): Promise<void> {
  if (busy) return;
  if (needsApproval && reason.trim() === "") {
    error = m.errors.reason_required;
    return;
  }
  busy = true;
  error = null;
  try {
    const r = await onapply(input);
    if (r.ok) onclose();
    else if (r.reason !== "needs_approval") error = m.errors[r.reason];
  } finally {
    busy = false;
  }
}
</script>

<Dialog.Root {open} onOpenChange={(o) => !o && onclose()}>
  <Dialog.Content showCloseButton={false} class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-[460px]" data-testid="discount-dialog">
    {#if open}
      <Dialog.Header>
        <Dialog.Title>{title}</Dialog.Title>
        <Dialog.Description>{m.lead}</Dialog.Description>
      </Dialog.Header>
      {#if presets.length > 0}
        <div class="grid gap-1.5" data-testid="discount-presets">
          <span class="text-[13px] font-medium">{m.presets}</span>
          <div class="flex flex-wrap gap-2">
            {#each presets as p (p.id)}
              <Button
                variant={presetActive && picked?.id === p.id ? "default" : "outline"}
                class="h-[48px] gap-2"
                aria-pressed={presetActive && picked?.id === p.id}
                data-testid={`discount-preset-${p.id}`}
                onclick={() => pick(p)}
              >
                <span>{p.name}</span>
                <span class="num text-[13px] opacity-80">{p.kind === "percent" ? `${percentText(p.value)}%` : formatIDR(p.value)}</span>
              </Button>
            {/each}
          </div>
        </div>
      {/if}
      <SegmentedControl class="w-full [&>button]:flex-1" options={kinds} value={kind} label={m.kind} testid="discount-kind" onchange={(k) => (kind = k)} />
      {#if kind === "percent"}
        <label class="grid gap-1.5">
          <span class="text-[13px] font-medium">{m.percentLabel}</span>
          <input
            type="text"
            inputmode="decimal"
            class="num h-[56px] rounded-md border border-input bg-card px-3 text-[22px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring"
            placeholder={m.percentPlaceholder}
            data-no-scan
            data-testid="discount-percent"
            bind:value={percent}
          />
        </label>
      {:else}
        <AmountPad class="mx-auto" label={m.amountLabel} bind:value={digits} showSubmit={false} amountTestId="discount-amount" />
      {/if}
      <div class="flex items-baseline justify-between rounded-lg border border-border bg-surface-sunken px-4 py-3 text-[14px]">
        <span class="num text-foreground-2">{fill(m.base, { amount: formatIDR(base) })}</span>
        <span class="num text-[18px] font-semibold" data-testid="discount-preview">{fill(m.preview, { amount: formatIDR(cut) })}</span>
      </div>
      <p class="text-[13px] text-foreground-2">{fill(m.limit, { percent: percentText(limitBp) })}</p>
      <label class="grid gap-1.5">
        <span class="text-[13px] font-medium">{needsApproval ? m.reasonRequired : m.reason}</span>
        <input
          type="text"
          class="h-[48px] rounded-md border border-input bg-card px-3 text-[15px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring"
          placeholder={m.reasonPlaceholder}
          maxlength={MAX_REASON}
          data-no-scan
          data-testid="discount-reason"
          bind:value={reason}
        />
      </label>
      {#if value > 0 && problem && problem !== "reason_required"}
        <Alert variant="warning"><AlertDescription>{m.errors[problem]}</AlertDescription></Alert>
      {/if}
      {#if error}
        <Alert variant="destructive" role="alert" data-testid="discount-error"><AlertDescription>{error}</AlertDescription></Alert>
      {/if}
      <Dialog.Footer class="gap-2">
        {#if current}
          <Button variant="outline" class="h-[48px] border-destructive/40 text-destructive-text" disabled={busy} data-testid="discount-remove" onclick={() => { onremove(); onclose(); }}>{m.remove}</Button>
        {/if}
        <Button variant="ghost" class="h-[48px]" disabled={busy} onclick={onclose}>{m.cancel}</Button>
        <Button class="h-[48px]" disabled={busy || problem !== null} data-testid="discount-apply" onclick={apply}>
          {needsApproval ? m.askApproval : m.apply}
        </Button>
      </Dialog.Footer>
    {/if}
  </Dialog.Content>
</Dialog.Root>
