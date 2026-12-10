<script lang="ts">
// "Persetujuan promo" on the customer detail: the status, who recorded it, the buttons to record a yes or a stop on
// the customer's word, and the link the customer can open to agree (sent by wa.me or copied). Shows nothing while the
// module is off or the account may not touch consent.
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { toast } from "@pos/ui/ui/sonner";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "../api/client.js";
import { session } from "../api/session.svelte.js";
import { fill } from "../catalog/text.js";
import { businessStore } from "../shell/instance.js";
import { dateTimeIn } from "../time.js";
import ConfirmDialog from "../ui/confirm-dialog.svelte";
import Panel from "../ui/panel.svelte";
import { BroadcastApi, broadcastProblemText, type Consent } from "./api.js";

let { customerId }: { customerId: string } = $props();
const c = messages.broadcast.consent;
const api = new BroadcastApi(makeApiClient(), () => session.businessId);

let consent = $state<Consent | null>(null);
let error = $state<string | null>(null);
let hidden = $state(false);
let confirmOpen = $state(false);
let busy = $state(false);
let run = 0;

onMount(() => void load(customerId));
$effect(() => {
  void load(customerId);
});

async function load(id: string) {
  const mine = ++run;
  const result = await api.consent(id);
  if (mine !== run) return;
  if (!result.ok) {
    // Module off (409) or no permission (403): this card does not exist for them.
    if (result.problem.status === 409 || result.problem.status === 403) hidden = true;
    else error = broadcastProblemText(result.problem);
    return;
  }
  hidden = false;
  consent = result.data;
}

async function record(action: "opt_in" | "opt_out") {
  busy = true;
  error = null;
  const result = await api.recordConsent(customerId, action);
  busy = false;
  confirmOpen = false;
  if (!result.ok) {
    error = broadcastProblemText(result.problem);
    return;
  }
  consent = result.data;
  toast.success(c.recorded);
}

async function copy() {
  if (!consent) return;
  if (!consent.opt_in_link) return;
  try {
    await navigator.clipboard.writeText(consent.opt_in_link);
    toast.success(c.copied);
  } catch {
    error = broadcastProblemText({ status: 0, code: "network" });
  }
}

const tone = $derived(
  consent?.status === "opted_in" ? "secondary" : consent?.status === "opted_out" ? "destructive" : "outline",
);
</script>

{#if !hidden && (consent || error)}
  <Panel title={c.title} description={c.lead} testid="consent-card">
    {#if error}<p class="text-[13px] text-destructive-text" role="alert">{error}</p>{/if}
    {#if consent}
      <div class="flex flex-wrap items-center gap-2">
        <Badge variant={tone} data-testid="consent-status">{c.status[consent.status]}</Badge>
        {#if consent.source}<span class="text-[13px] text-muted-foreground">{c.source[consent.source]}</span>{/if}
        {#if consent.status === "opted_in" && consent.consented_at}
          <span class="text-[13px] text-muted-foreground">{fill(c.since, { when: dateTimeIn(consent.consented_at, businessStore.timezone) })}</span>
        {:else if consent.status === "opted_out" && consent.opted_out_at}
          <span class="text-[13px] text-muted-foreground">{fill(c.since, { when: dateTimeIn(consent.opted_out_at, businessStore.timezone) })}</span>
        {/if}
      </div>
      {#if consent.status === "none" && consent.has_phone}
        <p class="text-[13px] text-muted-foreground" data-testid="consent-none-hint">{c.noneHint}</p>
      {:else if consent.status === "opted_out" && (consent.source === "stop_reply" || consent.source === "unsubscribe_link")}
        <p class="text-[13px] text-muted-foreground" data-testid="consent-customer-stop">{c.stoppedByCustomer}</p>
      {/if}
      {#if !consent.has_phone}
        <p class="text-[13px] text-foreground-2">{c.noPhone}</p>
      {:else}
        <div class="flex flex-wrap gap-2">
          {#if consent.status !== "opted_in"}
            <Button size="sm" disabled={busy} onclick={() => (confirmOpen = true)} data-testid="consent-optin">{c.optIn}</Button>
            {#if consent.wa_opt_in_link}
              <Button size="sm" variant="outline" href={consent.wa_opt_in_link} target="_blank" rel="noopener noreferrer" data-testid="consent-send-link">{c.sendLink}</Button>
            {/if}
            {#if consent.opt_in_link}<Button size="sm" variant="outline" onclick={copy}>{c.copyLink}</Button>{/if}
          {/if}
          {#if consent.status === "opted_in"}
            <Button size="sm" variant="outline" disabled={busy} onclick={() => record("opt_out")} data-testid="consent-optout">{c.optOut}</Button>
          {/if}
        </div>
      {/if}
      {#if consent.history.length > 0}
        <ul class="grid gap-0.5 text-[12px] text-muted-foreground" aria-label={c.history}>
          {#each consent.history as e (e.created_at + e.kind)}
            <li>{dateTimeIn(e.created_at, businessStore.timezone)}: {c.historyKind[e.kind]} ({c.source[e.source as keyof typeof c.source] ?? e.source})</li>
          {/each}
        </ul>
      {/if}
    {/if}
  </Panel>
  <ConfirmDialog
    bind:open={confirmOpen}
    title={c.optInConfirmTitle}
    description={c.optInConfirmBody + (consent?.consent_wording ?? "")}
    confirmLabel={c.optIn}
    {busy}
    onconfirm={() => record("opt_in")}
  />
{/if}
