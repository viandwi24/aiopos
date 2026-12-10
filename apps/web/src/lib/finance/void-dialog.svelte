<script lang="ts">
// Batalkan catatan (PAR-03): the entry stays, a reversing entry with the reason is written. The id of the
// reversing entry is made when the dialog opens (Idempotency-Key), so pressing twice writes it once.
import { Field } from "@pos/ui";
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
import { messages } from "#lib";
import { refusalKept } from "../api/result.js";
import { uuidv7 } from "../ids.js";
import { type FinanceApi, type FinanceEntry, financeProblemText } from "./api.js";

type Props = { entry: FinanceEntry | null; api: FinanceApi; ondone: () => void };
let { entry = $bindable(), api, ondone }: Props = $props();

const m = messages.finance.void;
let reason = $state("");
let id = $state(uuidv7());
let busy = $state(false);
let error = $state<string | null>(null);
let open = $state(false);

$effect(() => {
  if (entry && !open) {
    reason = "";
    id = uuidv7();
    error = null;
    open = true;
  }
});

$effect(() => {
  if (!open) entry = null;
});

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (!entry || busy) return;
  const text = reason.trim();
  if (text === "") {
    error = m.reasonRequired;
    return;
  }
  busy = true;
  const result = await api.void(entry.id, { id, reason: text });
  busy = false;
  if (!result.ok) {
    error = financeProblemText(result.problem);
    if (refusalKept(result.problem)) id = uuidv7();
    return;
  }
  toast.success(m.done);
  open = false;
  ondone();
}
</script>

<Dialog bind:open>
  <DialogContent>
    <form class="grid gap-4" onsubmit={submit} novalidate data-testid="void-form">
      <DialogHeader>
        <DialogTitle>{m.title}</DialogTitle>
        <DialogDescription>{m.lead}</DialogDescription>
      </DialogHeader>
      {#if error}
        <Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>
      {/if}
      <Field label={m.reason} placeholder={m.reasonPlaceholder} maxlength={300} autocomplete="off" bind:value={reason} data-testid="void-reason" />
      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => (open = false)}>{m.cancel}</Button>
        <Button type="submit" variant="destructive" disabled={busy} data-testid="void-submit">{busy ? m.working : m.confirm}</Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>
