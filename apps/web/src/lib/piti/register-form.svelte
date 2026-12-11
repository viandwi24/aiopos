<script lang="ts">
// Step 1: register the business as its own Piti sub-merchant (ADR-0023: kind `mandiri`). Safe to repeat.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { untrack } from "svelte";
import { messages } from "#lib";
import type { ApiProblem } from "../catalog/errors.js";
import Panel from "../ui/panel.svelte";
import type { Merchant, PitiApi } from "./api.js";
import { pitiProblemText } from "./errors.js";

let {
  api,
  defaultName,
  defaultOwner,
  onregistered,
}: { api: PitiApi; defaultName: string; defaultOwner: string; onregistered: (m: Merchant) => void } =
  $props();

const m = messages.piti.register;
let name = $state(untrack(() => defaultName));
let displayName = $state("");
let ownerName = $state(untrack(() => defaultOwner));
let ownerEmail = $state("");
let busy = $state(false);
let error = $state<string | null>(null);

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  if (name.trim().length < 2 || ownerName.trim().length < 2 || !/^\S+@\S+\.\S+$/.test(ownerEmail.trim())) {
    error = m.invalid;
    return;
  }
  busy = true;
  error = null;
  const r = await api.register({
    kind: "mandiri",
    name: name.trim(),
    ...(displayName.trim() ? { display_name: displayName.trim() } : {}),
    owner_name: ownerName.trim(),
    owner_email: ownerEmail.trim(),
  });
  busy = false;
  if (!r.ok) {
    error = pitiProblemText(r.problem as ApiProblem);
    return;
  }
  onregistered(r.data);
}
</script>

<Panel title={m.title} description={m.lead} testid="piti-register">
  <form class="grid gap-3 sm:grid-cols-2" onsubmit={submit}>
    <label class="grid gap-1.5 text-[13px] font-medium">{m.name}<Input bind:value={name} maxlength={100} data-testid="reg-name" /></label>
    <label class="grid gap-1.5 text-[13px] font-medium">{m.displayName}<Input bind:value={displayName} maxlength={100} /></label>
    <label class="grid gap-1.5 text-[13px] font-medium">{m.ownerName}<Input bind:value={ownerName} maxlength={120} data-testid="reg-owner" /></label>
    <label class="grid gap-1.5 text-[13px] font-medium">{m.ownerEmail}<Input bind:value={ownerEmail} type="email" data-testid="reg-email" /></label>
    {#if error}<div class="sm:col-span-2"><Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert></div>{/if}
    <div class="sm:col-span-2"><Button type="submit" disabled={busy} data-testid="reg-submit">{busy ? m.submitting : m.submit}</Button></div>
  </form>
</Panel>
