<script lang="ts">
// The two columns of the queue screen. Numbers only, as big as the screen allows (read from a few meters).
import { peran } from "#lib/messages/peran.js";
import type { QueueView } from "./queue";

const m = peran.queue;

let { view }: { view: QueueView } = $props();
</script>

<main class="flex h-dvh flex-col bg-background text-foreground" data-testid="queue-display">
  <div class="grid min-h-0 flex-1 grid-cols-2 divide-x divide-border">
    <section class="flex min-h-0 flex-col gap-4 p-8" aria-labelledby="q-preparing" data-testid="queue-preparing">
      <h1 id="q-preparing" class="text-[32px] font-semibold text-foreground-2">{m.preparing}</h1>
      <ul class="grid min-h-0 flex-1 auto-rows-min grid-cols-2 content-start gap-3 overflow-hidden">
        {#each view.board.preparing as e (e.number)}
          <li class="num rounded-lg border border-border bg-surface-sunken px-4 py-3 text-center text-[48px] leading-none font-semibold">{e.number}</li>
        {:else}
          <li class="col-span-2 text-[22px] text-foreground-2">{m.emptyPreparing}</li>
        {/each}
      </ul>
    </section>
    <section class="flex min-h-0 flex-col gap-4 bg-success-soft p-8" aria-labelledby="q-ready" data-testid="queue-ready">
      <h1 id="q-ready" class="text-[32px] font-semibold text-success-text">{m.ready}</h1>
      <ul class="grid min-h-0 flex-1 auto-rows-min grid-cols-2 content-start gap-3 overflow-hidden">
        {#each view.board.ready as e (e.number)}
          <li class="num rounded-lg border border-success-border bg-background px-4 py-3 text-center text-[64px] leading-none font-semibold text-success-text">{e.number}</li>
        {:else}
          <li class="col-span-2 text-[22px] text-foreground-2">{m.emptyReady}</li>
        {/each}
      </ul>
    </section>
  </div>
  {#if view.stale}
    <p class="bg-warning-soft px-4 py-2 text-center text-[16px] text-warning-text" role="status">{m.offline}</p>
  {/if}
</main>
