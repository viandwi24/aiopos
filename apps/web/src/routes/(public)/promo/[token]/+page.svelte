<script lang="ts">
// Promo consent page (MOD-10): the customer reads the wording, then presses one button to agree or to stop. The change
// is a POST, never a GET, so a link scanner cannot agree or stop for anyone.
import { createApiClient } from "@pos/contracts";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import MegaphoneIcon from "phosphor-svelte/lib/Megaphone";
import WarningCircleIcon from "phosphor-svelte/lib/WarningCircle";
import { onMount } from "svelte";
import { messages } from "#lib";
import { fill } from "#lib/catalog/text.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import { PUBLIC_API_URL } from "$app/env/public";
import type { PageProps } from "./$types";

let { params }: PageProps = $props();
const m = messages.broadcast.public;

type View = { business_name: string; wording: string; status: "none" | "opted_in" | "opted_out" };
let view = $state<View | null>(null);
let failure = $state<"invalid" | "rate" | "phone" | "other" | null>(null);
let done = $state<"in" | "out" | null>(null);
let busy = $state(false);

const client = createApiClient(`${PUBLIC_API_URL}/v1`, {
  credentials: "omit",
  referrerPolicy: "no-referrer",
});

function why(status: number, code?: string): "invalid" | "rate" | "phone" | "other" {
  if (status === 404) return "invalid";
  if (status === 429) return "rate";
  if (code === "broadcast_customer_phone_missing") return "phone";
  return "other";
}

onMount(async () => {
  try {
    const r = await client.GET("/public/broadcast/{token}", { params: { path: { token: params.token } } });
    if (r.data) view = r.data;
    else failure = why(r.response.status);
  } catch {
    failure = "other";
  }
});

async function act(action: "opt_in" | "opt_out") {
  if (busy) return;
  busy = true;
  failure = null;
  try {
    const r = await client.POST("/public/broadcast/{token}", {
      params: { path: { token: params.token } },
      body: { action },
    });
    if (r.data) {
      view = r.data;
      done = action === "opt_in" ? "in" : "out";
    } else failure = why(r.response.status, (r.error as { code?: string } | undefined)?.code);
  } catch {
    failure = "other";
  }
  busy = false;
}
</script>

<svelte:head>
  <title>{m.title}</title>
  <meta name="robots" content="noindex, nofollow" />
  <meta name="referrer" content="no-referrer" />
</svelte:head>

<main class="grid justify-items-center gap-4 py-6" data-testid="public-promo">
  {#if failure === "invalid"}
    <EmptyState icon={WarningCircleIcon} title={m.invalidTitle} description={m.invalid} testid="promo-invalid" />
  {:else if view === null && failure === null}
    <div class="grid w-full max-w-sm gap-3" role="status" aria-busy="true" aria-label={m.loading}>
      <Skeleton class="h-6 w-40" /><Skeleton class="h-32 w-full" />
    </div>
  {:else if view}
    <div class="grid w-full max-w-sm gap-3 rounded-xl border border-border bg-card p-5">
      <span class="grid size-10 place-items-center rounded-lg bg-secondary text-muted-foreground" aria-hidden="true"><MegaphoneIcon class="size-5" /></span>
      <p class="text-[13px] text-muted-foreground">{fill(m.from, { name: view.business_name })}</p>
      <p class="text-[15px]" data-testid="promo-wording">{view.wording}</p>
      <p class="text-[13px] text-foreground-2" data-testid="promo-status">
        {#if done === "in"}{m.doneIn}{:else if done === "out"}{m.doneOut}{:else if view.status === "opted_in"}{fill(m.statusIn, { name: view.business_name })}{:else if view.status === "opted_out"}{fill(m.statusOut, { name: view.business_name })}{:else}{m.statusNone}{/if}
      </p>
      {#if failure === "phone"}<p class="text-[13px] text-destructive-text" role="alert">{m.noPhone}</p>
      {:else if failure === "rate"}<p class="text-[13px] text-destructive-text" role="alert">{m.rateLimited}</p>
      {:else if failure}<p class="text-[13px] text-destructive-text" role="alert">{m.failed}</p>{/if}
      {#if view.status === "opted_in"}
        <Button variant="outline" disabled={busy} onclick={() => act("opt_out")} data-testid="promo-optout">{m.optOut}</Button>
      {:else}
        <Button disabled={busy} onclick={() => act("opt_in")} data-testid="promo-optin">{m.optIn}</Button>
        {#if view.status === "none"}<Button variant="outline" disabled={busy} onclick={() => act("opt_out")} data-testid="promo-decline">{m.optOut}</Button>{/if}
      {/if}
    </div>
  {:else}
    <EmptyState icon={WarningCircleIcon} title={m.invalidTitle} description={m.failed} testid="promo-error" />
  {/if}
</main>
