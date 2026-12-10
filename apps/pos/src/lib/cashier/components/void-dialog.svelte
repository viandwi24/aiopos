<script lang="ts">
// Void (CORE-23, K-14): a saved line or the whole unpaid bill, with a reason from the list ("Lainnya" needs a
// note). The caller asks a supervisor when the answer is `needs_approval` and calls again with the grant.
import { SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { messages } from "#lib";
import { MAX_VOID_NOTE, type VoidReason, type VoidResult } from "../engine-bills";

const m = messages.kasir.voids;

interface Props {
  open: boolean;
  title: string;
  onvoid: (reason: VoidReason, note: string) => Promise<VoidResult>;
  onclose: () => void;
}

let { open, title, onvoid, onclose }: Props = $props();

let reason = $state<VoidReason>("wrong_input");
let note = $state("");
let busy = $state(false);
let error = $state<string | null>(null);

$effect(() => {
  if (open) {
    reason = "wrong_input";
    note = "";
    error = null;
  }
});

const reasons = (["customer_cancelled", "wrong_input", "out_of_stock", "other"] as const).map((r) => ({
  value: r,
  label: m.reasons[r],
}));
const needsNote = $derived(reason === "other" && note.trim() === "");

async function submit(): Promise<void> {
  if (busy) return;
  busy = true;
  error = null;
  try {
    const r = await onvoid(reason, note);
    if (r === "ok") onclose();
    else if (r === "needs_approval")
      error = null; // cancelled at the PIN screen
    else
      error =
        r === "invalid"
          ? m.noteRequired
          : r === "has_payments"
            ? m.hasPayments
            : r === "below_paid"
              ? m.belowPaid
              : r === "expired"
                ? m.expired
                : m.failed;
  } finally {
    busy = false;
  }
}
</script>

<Dialog.Root {open} onOpenChange={(o) => !o && onclose()}>
  <Dialog.Content showCloseButton={false} class="sm:max-w-[560px]" data-testid="void-dialog">
    {#if open}
      <Dialog.Header>
        <Dialog.Title>{title}</Dialog.Title>
        <Dialog.Description>{m.lead}</Dialog.Description>
      </Dialog.Header>
      <div class="grid gap-1.5">
        <span class="text-[13px] font-medium">{m.reason}</span>
        <SegmentedControl class="flex-wrap" options={reasons} value={reason} label={m.reason} testid="void-reason" onchange={(v) => (reason = v)} />
      </div>
      <label class="grid gap-1.5">
        <span class="text-[13px] font-medium">{m.note}</span>
        <input
          type="text"
          class="h-[48px] rounded-md border border-input bg-card px-3 text-[15px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring"
          placeholder={m.notePlaceholder}
          maxlength={MAX_VOID_NOTE}
          data-no-scan
          data-testid="void-note"
          bind:value={note}
        />
      </label>
      {#if error}
        <Alert variant="destructive" role="alert"><AlertDescription data-testid="void-error">{error}</AlertDescription></Alert>
      {/if}
      <Dialog.Footer class="gap-2">
        <Button variant="outline" class="h-[48px]" disabled={busy} onclick={onclose}>{m.keep}</Button>
        <Button variant="destructive" class="h-[48px]" disabled={busy || needsNote} data-testid="void-confirm" onclick={submit}>{m.confirm}</Button>
      </Dialog.Footer>
    {/if}
  </Dialog.Content>
</Dialog.Root>
