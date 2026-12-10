<script lang="ts">
// Cashier header (DESIGN.md 3.13, K-04 revision): wordmark and place on the left; on the right the sync status
// (always here), the shift, the signed-in cashier (tap to switch), lock, and the menu. One row, 64 px.
import type { SyncStatus } from "@pos/sync";
import { StatusDot } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import ListIcon from "phosphor-svelte/lib/List";
import LockSimpleIcon from "phosphor-svelte/lib/LockSimple";
import type { Snippet } from "svelte";
import { fill, messages } from "#lib";
import type { StreamState } from "../../api/stream";
import { formatClock } from "../clock";
import type { Shift } from "../types";
import SyncIndicator from "./sync-indicator.svelte";

const m = messages.kasir;

interface Props {
  deviceLabel: string;
  cashierName: string;
  sync: SyncStatus | null;
  /** The live channel (SSE): shown in the sync details. */
  live?: StreamState;
  shift: Shift | null;
  /** The business uses a cash drawer (CORE-25 rule 6); without it there is no shift to show. */
  shiftRequired: boolean;
  timeZone: string;
  onswitch: () => void;
  onlock: () => void;
  onshift: () => void;
  onmenu: () => void;
  /** Extra tools (demo printer) shown before the status. */
  tools?: Snippet;
}

let {
  deviceLabel,
  cashierName,
  sync,
  live = "off",
  shift,
  shiftRequired,
  timeZone,
  onswitch,
  onlock,
  onshift,
  onmenu,
  tools,
}: Props = $props();

const initial = $derived(cashierName.trim().charAt(0).toUpperCase() || "?");
const iconButton = "size-[48px] rounded-md text-foreground-2";
</script>

<header class="flex h-[64px] shrink-0 items-center gap-2 border-b border-border bg-card ps-4 pe-2">
  <div class="flex min-w-0 items-baseline gap-2.5">
    <h1 class="font-wordmark text-[18px] font-semibold tracking-[-0.3px]">{m.title}</h1>
    <span class="num truncate text-[12px] text-foreground-2" data-testid="device-label">{deviceLabel}</span>
  </div>

  <div class="ms-auto flex items-center gap-1">
    {@render tools?.()}
    <SyncIndicator status={sync} {timeZone} {live} />

    {#if shiftRequired}
      <button
        type="button"
        class="inline-flex h-[48px] items-center rounded-md px-1.5 hover:bg-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        onclick={onshift}
        data-testid="shift-status"
      >
        {#if shift}
          <StatusDot tone="success" label={m.drawer.chipOpen} detail={formatClock(shift.opened_at, timeZone)} />
        {:else}
          <StatusDot tone="neutral" label={m.drawer.chipNone} />
        {/if}
      </button>
    {/if}

    <span class="mx-1 h-6 w-px bg-border" aria-hidden="true"></span>

    <button
      type="button"
      class="inline-flex h-[48px] max-w-[220px] items-center gap-2 rounded-md ps-1.5 pe-3 hover:bg-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
      title={m.header.switchHint}
      onclick={onswitch}
      data-testid="cashier-name"
    >
      <span class="grid size-8 shrink-0 place-items-center rounded-full bg-brand-soft text-[13px] font-semibold text-brand-soft-text" aria-hidden="true">{initial}</span>
      <span class="grid min-w-0 text-start leading-tight">
        <span class="text-[11px] text-foreground-2">{m.header.cashierLabel}</span>
        <span class="truncate text-[14px] font-medium">{cashierName}</span>
      </span>
      <span class="sr-only">{fill(m.header.cashier, { name: cashierName })} · {m.header.switchHint}</span>
    </button>

    <Button variant="ghost" size="icon" class={iconButton} aria-label={m.header.lock} title={m.header.lock} onclick={onlock} data-testid="lock">
      <LockSimpleIcon aria-hidden="true" class="size-5" />
    </Button>
    <Button variant="ghost" size="icon" class={iconButton} aria-label={m.header.menu} title={m.header.menu} onclick={onmenu} data-testid="menu">
      <ListIcon aria-hidden="true" class="size-5" />
    </Button>
  </div>
</header>
