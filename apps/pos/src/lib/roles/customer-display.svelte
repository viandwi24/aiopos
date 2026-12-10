<script lang="ts">
// The customer display (PKG-02, DESIGN.md section 5 "Monitor pelanggan"): the order on the left, the QRIS QR or the
// total on the right, "Terima kasih" after payment. It shows the numbers it is given and adds nothing up: the
// cashier computed them with `computeOrder`. Fixed layout for a monitor read from 1 to 2 meters, no scrolling.
import { formatIDR } from "@pos/ui";
import { qrMatrix, qrPath } from "@pos/ui/print";
import { fill } from "#lib";
import { peran } from "#lib/messages/peran.js";
import type { DisplayState } from "../api/display";

const m = peran.display;

let { state, offline = false }: { state: DisplayState; offline?: boolean } = $props();

const lines = $derived(state.lines ?? []);
const matrix = $derived(state.phase === "qris" && state.qris ? qrMatrix(state.qris) : null);
const size = $derived(matrix ? matrix.length + 8 : 0);
</script>

<main class="flex h-dvh flex-col bg-background text-foreground" data-testid="customer-display" data-phase={state.phase}>
  {#if state.phase === "idle"}
    <div class="grid flex-1 place-content-center gap-3 text-center">
      <h1 class="text-[44px] font-semibold">{m.welcome}</h1>
      <p class="text-[20px] text-foreground-2">{m.welcomeHint}</p>
    </div>
  {:else if state.phase === "thanks"}
    <div class="grid flex-1 place-content-center gap-4 text-center" data-testid="display-thanks">
      <h1 class="text-[44px] font-semibold">{m.thanks}</h1>
      {#if (state.change ?? 0) > 0}
        <p class="text-[24px]">{m.change} <span class="num font-semibold">{formatIDR(state.change ?? 0)}</span></p>
      {/if}
      <p class="text-[20px] text-foreground-2">{m.thanksHint}</p>
    </div>
  {:else}
    <div class="grid min-h-0 flex-1 grid-cols-[1fr_440px]">
      <section class="flex min-h-0 flex-col gap-3 p-8" aria-label={m.order}>
        <h1 class="text-[20px] font-semibold text-foreground-2">{m.order}</h1>
        <ul class="flex min-h-0 flex-1 flex-col gap-2 overflow-hidden" data-testid="display-lines">
          {#each lines as line, i (i)}
            <li class="flex items-baseline justify-between gap-4 border-b border-border pb-2 text-[20px]">
              <span class="min-w-0 truncate"><span class="num text-foreground-2">{line.qty}×</span> {line.name}</span>
              <span class="num shrink-0 font-medium">{formatIDR(line.total)}</span>
            </li>
          {/each}
          {#if (state.more ?? 0) > 0}
            <li class="text-[18px] text-foreground-2">{fill(m.more, { count: state.more ?? 0 })}</li>
          {/if}
        </ul>
        <dl class="grid gap-1 text-[18px]">
          <div class="flex justify-between"><dt class="text-foreground-2">{m.subtotal}</dt><dd class="num">{formatIDR(state.subtotal ?? 0)}</dd></div>
          {#if (state.discount ?? 0) > 0}
            <div class="flex justify-between"><dt class="text-foreground-2">{m.discount}</dt><dd class="num">-{formatIDR(state.discount ?? 0)}</dd></div>
          {/if}
          {#if (state.extra ?? 0) !== 0}
            <div class="flex justify-between"><dt class="text-foreground-2">{m.extra}</dt><dd class="num">{formatIDR(state.extra ?? 0)}</dd></div>
          {/if}
        </dl>
      </section>
      <aside class="flex flex-col items-center justify-center gap-4 border-s border-border bg-surface-sunken p-8 text-center">
        <span class="text-[20px] text-foreground-2">{m.total}</span>
        <span class="num text-[44px] leading-none font-semibold tracking-[-1.5px]" data-testid="display-total">{formatIDR(state.total ?? 0)}</span>
        {#if matrix}
          <svg
            viewBox="0 0 {size} {size}"
            class="size-[320px] rounded-md bg-white text-black"
            role="img"
            aria-label={m.qrLabel}
            shape-rendering="crispEdges"
            data-testid="display-qr"
          ><path d={qrPath(matrix)} fill="currentColor" /></svg>
          <p class="text-[22px] font-medium">{m.scan}</p>
          <p class="text-[16px] text-foreground-2">{m.scanHint}</p>
        {/if}
      </aside>
    </div>
  {/if}
  {#if offline}
    <p class="bg-warning-soft px-4 py-2 text-center text-[16px] text-warning-text" role="status">{m.offline}</p>
  {/if}
</main>
