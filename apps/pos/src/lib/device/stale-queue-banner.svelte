<script lang="ts">
import type { SyncStatus } from "@pos/sync";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { onMount } from "svelte";
import { fill, messages } from "#lib";
import { isStale, waitingAge } from "./stale-age";

// Shown when a sale has waited longer than 24 hours to reach the server (issue #128). The sales are still on the
// device; the warning says so plainly and what to do. Give it the sync status of the cashier.
interface Props {
  status: SyncStatus | null;
  /** Fixed clock for tests. Without it the banner reads the clock itself and looks again every minute. */
  nowMs?: number;
}

let { status, nowMs }: Props = $props();

const TICK_MS = 60_000;
let clock = $state(Date.now());
onMount(() => {
  clock = Date.now();
  const timer = setInterval(() => {
    clock = Date.now();
  }, TICK_MS);
  return () => clearInterval(timer);
});

const m = messages.perangkat.staleQueue;
const now = $derived(nowMs ?? clock);
const stale = $derived(status !== null && isStale(status, now));
const age = $derived.by(() => {
  if (!status || status.oldestPendingMs === null) return "";
  const a = waitingAge(status.oldestPendingMs, now);
  return a.unit === "days" ? fill(m.ageDays, { days: a.value }) : fill(m.ageHours, { hours: a.value });
});
</script>

{#if status && stale}
  <div class="px-4 pt-3" data-testid="stale-queue-banner">
    <Alert variant="warning" role="alert">
      <AlertDescription>
        <strong>{m.title}.</strong>
        {fill(m.body, { count: status.pending, age })}
      </AlertDescription>
    </Alert>
  </div>
{/if}
