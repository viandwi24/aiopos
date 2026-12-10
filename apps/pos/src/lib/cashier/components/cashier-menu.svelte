<script lang="ts">
// "Menu" sheet of the cashier: shift and cash, switch cashier, lock, device info. Next-wave entries (history,
// open bills, sync details) come in through `items` or the cashier.nav slot (extensions.ts); nothing unbuilt shows.
import { Slot } from "@pos/ui/modules";
import { Button } from "@pos/ui/ui/button";
import * as Sheet from "@pos/ui/ui/sheet";
import CashRegisterIcon from "phosphor-svelte/lib/CashRegister";
import ClockCounterClockwiseIcon from "phosphor-svelte/lib/ClockCounterClockwise";
import DeviceTabletIcon from "phosphor-svelte/lib/DeviceTablet";
import LockSimpleIcon from "phosphor-svelte/lib/LockSimple";
import UserSwitchIcon from "phosphor-svelte/lib/UserSwitch";
import { messages } from "#lib";
import type { MenuItem } from "../extensions";

const m = messages.kasir.menu;

interface Props {
  open: boolean;
  /** The business uses a cash drawer: offer "Shift dan kas". */
  shiftRequired: boolean;
  onshift: () => void;
  onswitch: () => void;
  onlock: () => void;
  /** Transaction history (CORE-34). */
  onhistory?: () => void;
  /** Extension point: more entries. */
  items?: MenuItem[];
}

let { open = $bindable(), shiftRequired, onshift, onswitch, onlock, onhistory, items = [] }: Props = $props();

const row = "h-[56px] w-full justify-start gap-3 px-4 text-[15px] font-medium";

function pick(fn: () => void): void {
  open = false;
  fn();
}
</script>

<Sheet.Root bind:open>
  <Sheet.Content side="right" showCloseButton={false} class="w-[320px] gap-0 p-0 sm:max-w-[320px]" data-testid="cashier-menu">
    <Sheet.Header class="border-b border-border px-4 py-4">
      <Sheet.Title class="text-[15px] font-semibold">{m.title}</Sheet.Title>
    </Sheet.Header>
    <nav class="grid gap-1 p-2" aria-label={m.title}>
      {#if shiftRequired}
        <Button variant="ghost" class={row} onclick={() => pick(onshift)} data-testid="menu-shift">
          <CashRegisterIcon aria-hidden="true" class="size-5" />{m.shift}
        </Button>
      {/if}
      {#if onhistory}
        <Button variant="ghost" class={row} onclick={() => pick(onhistory)} data-testid="menu-history">
          <ClockCounterClockwiseIcon aria-hidden="true" class="size-5" />{m.history}
        </Button>
      {/if}
      <Button variant="ghost" class={row} onclick={() => pick(onswitch)}>
        <UserSwitchIcon aria-hidden="true" class="size-5" />{m.switch}
      </Button>
      <Button variant="ghost" class={row} onclick={() => pick(onlock)}>
        <LockSimpleIcon aria-hidden="true" class="size-5" />{m.lock}
      </Button>
      {#each items as item (item.id)}
        <Button variant="ghost" class={row} onclick={() => pick(item.onselect)}>{item.label}</Button>
      {/each}
      <Slot name="cashier.nav" props={{ close: () => (open = false) }} />
      <span class="my-1 h-px bg-border" aria-hidden="true"></span>
      <Button variant="ghost" class={row} href="/perangkat">
        <DeviceTabletIcon aria-hidden="true" class="size-5" />{m.device}
      </Button>
    </nav>
    <div class="mt-auto border-t border-border p-3">
      <Button variant="outline" class="h-[48px] w-full" onclick={() => (open = false)}>{m.close}</Button>
    </div>
  </Sheet.Content>
</Sheet.Root>
