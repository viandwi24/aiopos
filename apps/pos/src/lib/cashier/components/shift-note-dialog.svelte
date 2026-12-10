<script lang="ts">
// The note the server asked for after a blind close (CORE-27 rule 3, `note_required`): the variance passed the
// owner's limit and the close had no note. The shift is already closed; this sends `shift.note`. The cashier never
// sees the variance itself.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { messages } from "#lib";
import { toast } from "#lib/toast.svelte.js";
import { MAX_CASH_NOTE } from "../cash";

const m = messages.kasir.shiftNote;

interface Props {
  open: boolean;
  onsend: (note: string) => Promise<"ok" | "invalid" | "failed">;
  onlater: () => void;
}

let { open, onsend, onlater }: Props = $props();

let note = $state("");
let busy = $state(false);
let failed = $state(false);

$effect(() => {
  if (open) {
    note = "";
    failed = false;
  }
});

async function send(): Promise<void> {
  if (busy || note.trim() === "") return;
  busy = true;
  failed = false;
  try {
    const r = await onsend(note);
    if (r === "ok") toast.success(m.sent);
    else failed = true;
  } finally {
    busy = false;
  }
}
</script>

<Dialog.Root {open} onOpenChange={(o) => !o && onlater()}>
  <Dialog.Content showCloseButton={false} class="sm:max-w-[460px]" data-testid="shift-note-dialog">
    {#if open}
      <Dialog.Header>
        <Dialog.Title>{m.title}</Dialog.Title>
        <Dialog.Description>{m.body}</Dialog.Description>
      </Dialog.Header>
      <label class="grid gap-1.5">
        <span class="text-[13px] font-medium">{m.label}</span>
        <input
          type="text"
          class="h-[48px] rounded-md border border-input bg-card px-3 text-[15px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring"
          placeholder={m.placeholder}
          maxlength={MAX_CASH_NOTE}
          data-no-scan
          data-testid="shift-note-input"
          bind:value={note}
        />
      </label>
      {#if failed}
        <Alert variant="destructive" role="alert"><AlertDescription>{m.failed}</AlertDescription></Alert>
      {/if}
      <Dialog.Footer class="gap-2">
        <Button variant="ghost" class="h-[48px]" disabled={busy} onclick={onlater}>{m.later}</Button>
        <Button class="h-[48px]" disabled={busy || note.trim() === ""} data-testid="shift-note-send" onclick={send}>{m.send}</Button>
      </Dialog.Footer>
    {/if}
  </Dialog.Content>
</Dialog.Root>
