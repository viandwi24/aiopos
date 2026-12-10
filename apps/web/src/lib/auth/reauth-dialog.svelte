<script lang="ts">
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
import { messages } from "#lib";
import type { Reauth } from "./reauth.svelte.js";

let { reauth, lead }: { reauth: Reauth; lead?: string } = $props();
const m = messages.reauth;

let password = $state("");
let missing = $state<string | undefined>();

$effect(() => {
  if (!reauth.open) {
    password = "";
    missing = undefined;
  }
});

function submit(event: SubmitEvent) {
  event.preventDefault();
  if (password === "") {
    missing = m.required;
    return;
  }
  missing = undefined;
  void reauth.submit(password);
}
</script>

<Dialog open={reauth.open} onOpenChange={(open) => { if (!open) reauth.cancel(); }}>
  <DialogContent>
    <form class="grid gap-4" onsubmit={submit} novalidate>
      <DialogHeader>
        <DialogTitle>{m.title}</DialogTitle>
        <DialogDescription>{lead ?? m.lead}</DialogDescription>
      </DialogHeader>
      {#if reauth.error}
        <Alert variant="destructive" role="alert"><AlertDescription>{reauth.error}</AlertDescription></Alert>
      {/if}
      <Field label={m.password} type="password" autocomplete="current-password" bind:value={password} error={missing} />
      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => reauth.cancel()}>{m.cancel}</Button>
        <Button type="submit" disabled={reauth.busy}>{reauth.busy ? m.checking : m.confirm}</Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>
