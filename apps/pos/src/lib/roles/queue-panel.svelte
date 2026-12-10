<script lang="ts">
// "Antrean" in the cashier's Menu (PKG-02): today's paid orders of this device with where each stands on the queue
// screen, and the three taps: "Panggil" (ready), "Kembalikan" (preparing), "Sudah diambil" (leaves the screen).
// Each tap queues a `queue.update` mutation in the outbox (a new event, never an edit); only the standing is read
// from the server (`GET /v1/queue`), and without an answer the list still works, standing unknown.
import { uuidv7 } from "@pos/sync";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { peran } from "#lib/messages/peran.js";
import { toast } from "#lib/toast.svelte.js";
import { API_BASE_URL } from "../api/base-url";
import { makeDisplayApi, type QueueBoard } from "../api/display";
import type { HistoryEntry } from "../cashier/history";
import { getModuleHost } from "../cashier/module-host.svelte";
import { readToken } from "../device/storage";
import { type QueueStatus, queueMutation, queueNumber, standing } from "./queue";

const m = peran.queue.panel;

let { open = $bindable(), load }: { open: boolean; load: () => Promise<HistoryEntry[]> } = $props();

const host = $derived(getModuleHost());
let entries = $state.raw<HistoryEntry[]>([]);
let board = $state.raw<QueueBoard | null>(null);
let busy = $state(false);

/** Today's sales that were paid and not refunded in full, newest first. */
function today(list: HistoryEntry[], now: Date): HistoryEntry[] {
  const day = now.toDateString();
  return list
    .filter((e) => e.status !== "refunded" && new Date(e.closed_at).toDateString() === day)
    .sort((a, b) => b.closed_at.localeCompare(a.closed_at));
}

async function refresh(): Promise<void> {
  if (!host) return;
  const api = makeDisplayApi({ baseUrl: API_BASE_URL, readToken: () => readToken(host.store) });
  const [list, b] = await Promise.all([load(), api.queue()]);
  entries = today(list, new Date());
  board = b;
}

$effect(() => {
  if (open) void refresh();
});

async function set(e: HistoryEntry, status: QueueStatus): Promise<void> {
  if (!host || busy) return;
  busy = true;
  try {
    const session = await host.session();
    if (!session) return;
    await host.store.write({ mutations: [queueMutation(e.id, status, session.membership_id, uuidv7())] });
    host.kick();
    // Show the answer the way the screen will: no wait for the server, so the next read of the board may lag.
    if (board) {
      const n = queueNumber(e.number);
      const entry = { number: n, since: new Date().toISOString() };
      const keep = (list: QueueBoard["ready"]) => list.filter((x) => x.number !== n);
      board = {
        preparing: status === "preparing" ? [...keep(board.preparing), entry] : keep(board.preparing),
        ready: status === "ready" ? [...keep(board.ready), entry] : keep(board.ready),
      };
    }
  } catch {
    toast.error(m.failed);
  } finally {
    busy = false;
  }
}
</script>

<Dialog.Root bind:open>
  <Dialog.Content showCloseButton={false} class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-[560px]" data-testid="queue-panel">
    <Dialog.Header>
      <Dialog.Title>{m.title}</Dialog.Title>
      <Dialog.Description>{m.lead}</Dialog.Description>
    </Dialog.Header>
    {#if entries.length === 0}
      <p class="py-6 text-center text-[15px] text-foreground-2" role="status">{m.empty}</p>
    {:else}
      <ul class="grid gap-2">
        {#each entries as e (e.id)}
          {@const at = standing(board, e.number)}
          <li class="flex items-center justify-between gap-3 rounded-lg border border-border p-3" data-testid="queue-row" data-standing={at ?? "none"}>
            <div class="grid min-w-0">
              <span class="num text-[18px] font-semibold">{queueNumber(e.number)}</span>
              <span class="text-[13px] text-foreground-2">{at === "ready" ? m.statusReady : at === "preparing" ? m.statusPreparing : m.statusNone}</span>
            </div>
            <div class="flex shrink-0 gap-2">
              {#if at === "ready"}
                <Button variant="outline" class="h-[48px]" disabled={busy} onclick={() => void set(e, "preparing")}>{m.back}</Button>
                <Button class="h-[48px]" disabled={busy} onclick={() => void set(e, "done")}>{m.taken}</Button>
              {:else}
                <Button class="h-[48px]" disabled={busy} onclick={() => void set(e, "ready")}>{m.call}</Button>
              {/if}
            </div>
          </li>
        {/each}
      </ul>
    {/if}
    <Dialog.Footer>
      <Button variant="ghost" class="h-[48px]" onclick={() => (open = false)}>{m.close}</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
