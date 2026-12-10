<script lang="ts">
// "Are you sure?" for an action that cannot be taken back with one tap (docs/ux/ux-principles.md 3).
// The screen keeps the state; this only draws it. An error stays inside the dialog so the person can retry.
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
import { messages } from "#lib";

let {
  open = $bindable(false),
  title,
  description,
  confirmLabel,
  destructive = false,
  busy = false,
  error = null,
  onconfirm,
}: {
  open?: boolean;
  title: string;
  description?: string;
  confirmLabel: string;
  destructive?: boolean;
  busy?: boolean;
  error?: string | null;
  onconfirm: () => void;
} = $props();
const m = messages.shell.confirm;
</script>

<Dialog bind:open>
  <DialogContent>
    <DialogHeader>
      <DialogTitle>{title}</DialogTitle>
      {#if description}<DialogDescription>{description}</DialogDescription>{/if}
    </DialogHeader>
    {#if error}
      <Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>
    {/if}
    <DialogFooter>
      <Button variant="outline" onclick={() => (open = false)}>{m.cancel}</Button>
      <Button variant={destructive ? "destructive" : "default"} disabled={busy} onclick={onconfirm}>
        {busy ? m.working : confirmLabel}
      </Button>
    </DialogFooter>
  </DialogContent>
</Dialog>
