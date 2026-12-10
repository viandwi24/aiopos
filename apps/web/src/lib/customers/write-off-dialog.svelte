<script lang="ts">
// Write a kasbon off (CORE-20 rule 6, owner only): a confirm dialog with a required reason. Nothing is deleted;
// the server keeps the unpaid rest in `written_off_amount`.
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
import { toast } from "@pos/ui/ui/sonner";
import { untrack } from "svelte";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import type { CustomersApi, Receivable } from "./api.js";
import { customerProblemText, MAX_REASON, writeOffReason } from "./rules.js";

let {
  open = $bindable(false),
  receivable,
  api,
  onsaved,
}: {
  open?: boolean;
  receivable: Receivable;
  api: CustomersApi;
  onsaved: (receivable: Receivable) => void;
} = $props();

const m = messages.customers.writeOff;

let reason = $state("");
let reasonError = $state<string | null>(null);
let error = $state<string | null>(null);
let busy = $state(false);

$effect(() => {
  if (open)
    untrack(() => {
      reason = "";
      reasonError = null;
      error = null;
      busy = false;
    });
});

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  error = null;
  const text = writeOffReason(reason);
  reasonError = text === null ? m.reasonError : null;
  if (text === null) return;
  busy = true;
  const result = await api.writeOff(receivable.id, text);
  busy = false;
  if (!result.ok) {
    error = customerProblemText(result.problem);
    return;
  }
  open = false;
  toast.success(m.done);
  onsaved(result.data);
}
</script>

<Dialog bind:open>
  <DialogContent>
    <DialogHeader>
      <DialogTitle>{m.title}</DialogTitle>
      <DialogDescription>
        {fill(m.lead, { amount: formatIDR(receivable.outstanding), name: receivable.customer_name })}
      </DialogDescription>
    </DialogHeader>
    <form class="grid gap-4" onsubmit={submit} novalidate data-testid="write-off-form">
      {#if error}
        <Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>
      {/if}
      <div class="grid gap-1.5">
        <label for="write-off-reason" class="text-[13px] font-medium text-foreground">{m.reason}</label>
        <textarea
          id="write-off-reason"
          rows="3"
          maxlength={MAX_REASON}
          placeholder={m.reasonPlaceholder}
          class="min-h-16 w-full rounded-md border border-input bg-card px-3 py-2 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring"
          aria-invalid={reasonError ? "true" : undefined}
          bind:value={reason}
        ></textarea>
        {#if reasonError}<p class="text-[13px] text-destructive-text" role="alert">{reasonError}</p>{/if}
      </div>
      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" variant="destructive" disabled={busy}>{busy ? messages.common.saving : m.confirm}</Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>
