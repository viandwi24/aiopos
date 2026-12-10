<script lang="ts">
// One short text from the cashier: the label of a new open bill, a new label, the reason for a lower quantity.
// The caller checks the text; a refusal comes back as `error` and the dialog stays open.
import { Field } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";

interface Props {
  open: boolean;
  title: string;
  lead?: string;
  label: string;
  placeholder?: string;
  confirm: string;
  cancel: string;
  /** Starting text each time the dialog opens. */
  initial?: string;
  maxlength?: number;
  testid?: string;
  /** Answers an error text to show, or null when done. */
  onsubmit: (text: string) => Promise<string | null> | string | null;
  onclose: () => void;
}

let {
  open,
  title,
  lead,
  label,
  placeholder,
  confirm,
  cancel,
  initial = "",
  maxlength = 200,
  testid = "text-prompt",
  onsubmit,
  onclose,
}: Props = $props();

let value = $state("");
let error = $state<string | null>(null);
let busy = $state(false);

$effect(() => {
  if (open) {
    value = initial;
    error = null;
  }
});

async function submit(e: SubmitEvent): Promise<void> {
  e.preventDefault();
  if (busy) return;
  busy = true;
  try {
    error = await onsubmit(value);
  } finally {
    busy = false;
  }
}
</script>

<Dialog.Root {open} onOpenChange={(o) => !o && onclose()}>
  <Dialog.Content showCloseButton={false} class="sm:max-w-[460px]" data-testid={testid}>
    {#if open}
      <form class="grid gap-4" onsubmit={submit}>
        <Dialog.Header>
          <Dialog.Title>{title}</Dialog.Title>
          {#if lead}<Dialog.Description>{lead}</Dialog.Description>{/if}
        </Dialog.Header>
        <Field {label} {placeholder} {maxlength} touch bind:value error={error ?? undefined} data-no-scan data-testid={`${testid}-input`} />
        <Dialog.Footer class="gap-2">
          <Button type="button" variant="outline" class="h-[48px]" disabled={busy} onclick={onclose}>{cancel}</Button>
          <Button type="submit" class="h-[48px]" disabled={busy || value.trim() === ""} data-testid={`${testid}-confirm`}>{confirm}</Button>
        </Dialog.Footer>
      </form>
    {/if}
  </Dialog.Content>
</Dialog.Root>
