<script lang="ts">
// Always-visible sync status (CORE-33, ux-principles section 5): a dot and a word in the same corner of every
// cashier screen. Tapping it explains what the word means and what to do (K-20, short form).
import type { SyncStatus } from "@pos/sync";
import { StatusDot } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { messages } from "#lib";
import type { StreamState } from "../../api/stream";
import { syncView } from "../../sync/view";
import { formatClock } from "../clock";

const m = messages.kasir.sync;

interface Props {
  status: SyncStatus | null;
  timeZone: string;
  /** The live channel (SSE, US-144): open bills from other devices arrive within seconds while it is `live`. */
  live?: StreamState;
}

let { status, timeZone, live = "off" }: Props = $props();
const lm = messages.kasir.live;

const view = $derived(syncView(status));
let open = $state(false);
</script>

{#if view && status}
  <button
    type="button"
    class="inline-flex h-[48px] items-center rounded-md px-1.5 hover:bg-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
    title={view.sentence}
    aria-label={`${m.label}: ${view.label}`}
    onclick={() => (open = true)}
  >
    <StatusDot tone={view.tone} label={view.label} live data-testid="sync-status" />
    {#if live === "live" && status.online}<span class="sr-only" data-testid="sync-live">{lm.live}</span>{/if}
  </button>

  <Dialog.Root bind:open>
    <Dialog.Content showCloseButton={false} class="sm:max-w-[420px]" data-testid="sync-details">
      <Dialog.Header>
        <Dialog.Title>{m.detailsTitle}</Dialog.Title>
        <Dialog.Description>{view.sentence}</Dialog.Description>
      </Dialog.Header>
      <dl class="grid gap-2 text-[14px]">
        <div class="flex justify-between"><dt class="text-foreground-2">{m.pendingCount}</dt><dd class="num">{status.pending}</dd></div>
        <div class="flex justify-between"><dt class="text-foreground-2">{m.reviewCount}</dt><dd class="num">{status.needsReview}</dd></div>
        <div class="flex justify-between">
          <dt class="text-foreground-2">{lm.label}</dt>
          <dd data-testid="sync-live-state">{lm[live]}</dd>
        </div>
        <div class="flex justify-between">
          <dt class="text-foreground-2">{m.lastSync}</dt>
          <dd class="num">{status.lastSyncAt ? formatClock(status.lastSyncAt, timeZone) : m.never}</dd>
        </div>
      </dl>
      <Dialog.Footer>
        <Button variant="outline" class="h-[48px]" onclick={() => (open = false)}>{m.close}</Button>
      </Dialog.Footer>
    </Dialog.Content>
  </Dialog.Root>
{/if}
