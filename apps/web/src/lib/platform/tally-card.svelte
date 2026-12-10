<script lang="ts">
// The daily-sales card of insights.daily_tally, shown in the owner.home_cards slot (#42). Gross sales of today in the
// business time zone, per hour. It starts with all outlets together (no outlet_id); with several outlets a select picks one.

import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@pos/ui/ui/card";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { DevicesApi, type Outlet } from "#lib/devices/api.js";
import { type DailyTally, PlatformApi } from "./api.js";
import { tallyProblemText } from "./errors.js";
import { dateText, hourBars, sinceText } from "./summary.js";

const m = messages.platform.tally;
const client = makeApiClient();
const api = new PlatformApi(client, () => session.businessId);
const devices = new DevicesApi(client, () => session.businessId);

const REFRESH_MS = 60_000;

let outlets = $state<Outlet[]>([]);
/** Empty means all outlets, the server's default. */
let outletId = $state("");
let tally = $state<DailyTally | null>(null);
let error = $state<string | null>(null);
let loading = $state(true);

// Counts the reads; only the last one may fill the card (a slow earlier answer is for another outlet).
let latest = 0;

const bars = $derived(tally ? hourBars(tally.hours) : []);
const since = $derived(tally ? sinceText(tally) : null);

async function read() {
  const mine = ++latest;
  const result = await api.dailyTally(outletId === "" ? null : outletId);
  if (mine !== latest) return;
  loading = false;
  if (!result.ok) {
    error = tallyProblemText(result.problem);
    return;
  }
  error = null;
  tally = result.data;
}

// The sales of all outlets come first; the outlet list only feeds the select, so a failure there is not shown.
async function start() {
  const [, list] = await Promise.all([read(), devices.outlets()]);
  if (list.ok) outlets = (list.data.items ?? []).flatMap((o) => (o.id && o.name ? [o as Outlet] : []));
}

onMount(() => {
  void start();
  const timer = setInterval(() => void read(), REFRESH_MS);
  return () => clearInterval(timer);
});

function choose(id: string) {
  outletId = id;
  tally = null;
  loading = true;
  void read();
}
</script>

<Card data-testid="tally-card" class="gap-3">
  <CardHeader>
    <CardTitle>{m.title}</CardTitle>
    <CardDescription>{tally ? dateText(tally.date) : ""}</CardDescription>
  </CardHeader>
  <CardContent class="grid gap-3">
    {#if outlets.length > 1}
      <label class="grid gap-1 text-sm">
        {m.outlet}
        <select
          class="h-9 rounded-md border border-input bg-background px-2 text-sm outline-none focus-visible:shadow-ring"
          value={outletId}
          onchange={(event) => choose(event.currentTarget.value)}
          data-testid="tally-outlet"
        >
          <option value="">{m.allOutlets}</option>
          {#each outlets as outlet (outlet.id)}
            <option value={outlet.id}>{outlet.name}</option>
          {/each}
        </select>
      </label>
    {/if}

    {#if error && !tally}
      <div class="grid gap-2" role="alert">
        <p>{error}</p>
        <Button variant="outline" class="w-fit" onclick={() => read()}>{m.retry}</Button>
      </div>
    {:else if loading}
      <Skeleton class="h-16 w-full" aria-label={m.loading} />
    {:else if tally}
      <!-- One row each: a figure of Rp12.345.678 at 28px does not fit beside another one in a 320px card. -->
      <dl class="grid gap-3">
        <div>
          <dt class="text-[13px] text-muted-foreground">{m.transactions}</dt>
          <dd class="font-mono text-[28px] leading-tight tracking-[-0.5px]" data-testid="tally-orders">{tally.order_count}</dd>
        </div>
        <div>
          <dt class="text-[13px] text-muted-foreground">{m.revenue}</dt>
          <dd class="font-mono text-[28px] leading-tight tracking-[-0.5px]" data-testid="tally-revenue">{formatIDR(tally.revenue)}</dd>
        </div>
      </dl>
      {#if tally.gross_only}
        <p class="text-xs text-muted-foreground" data-testid="tally-gross-note">{m.grossNote}</p>
      {/if}

      {#if tally.order_count === 0 || bars.length === 0}
        <p class="text-foreground-2" data-testid="tally-empty">{m.empty}</p>
      {:else}
        <div class="grid gap-1">
          <p class="text-[13px] text-muted-foreground">{m.byHour}</p>
          <ul class="grid gap-1" data-testid="tally-hours">
            {#each bars as bar (bar.hour)}
              <li class="grid grid-cols-[88px_1fr] items-center gap-2 text-xs" data-testid="tally-hour" title={bar.text}>
                <span class="font-mono text-muted-foreground">{bar.label}</span>
                <span class="h-2 rounded-full bg-muted">
                  <span class="block h-2 rounded-full bg-primary" style="width: {bar.percent}%"></span>
                </span>
                <span class="sr-only">{bar.text}</span>
              </li>
            {/each}
          </ul>
        </div>
      {/if}

      {#if since}
        <p class="text-xs text-muted-foreground" data-testid="tally-since">{since}</p>
      {/if}
      {#if error}
        <p class="text-xs text-destructive" role="alert">{error}</p>
      {/if}
    {/if}
  </CardContent>
</Card>
