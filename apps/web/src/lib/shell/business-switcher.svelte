<script lang="ts">
// The business switcher at the top of the dark sidebar (DESIGN 3.13, A-03, US-012): letter avatar in the
// logo colour, the business name and the role, and a menu with the other businesses and "Tambah usaha".
// Switching changes only which X-Business-Id is sent; the layout re-renders the page for the new business.
import { toast } from "@pos/ui/ui/sonner";
import CaretUpDownIcon from "phosphor-svelte/lib/CaretUpDown";
import CheckIcon from "phosphor-svelte/lib/Check";
import PlusIcon from "phosphor-svelte/lib/Plus";
import { messages } from "#lib";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import { initials } from "./nav.js";

let { onchosen }: { onchosen?: () => void } = $props();

const m = messages.shell.switcher;
const roles = messages.auth.menu.roles;

let open = $state(false);
let root = $state<HTMLDivElement | null>(null);
const uid = $props.id();

function choose(id: string) {
  open = false;
  if (id === session.businessId) return;
  session.choose(id);
  const name = session.business?.name ?? "";
  toast.success(fill(m.switched, { name }));
  onchosen?.();
}

function onWindowClick(event: MouseEvent) {
  if (open && root && !root.contains(event.target as Node)) open = false;
}

function onKey(event: KeyboardEvent) {
  if (open && event.key === "Escape") {
    open = false;
    root?.querySelector<HTMLButtonElement>("button")?.focus();
  }
}
</script>

<svelte:window onclick={onWindowClick} onkeydown={onKey} />

<div class="relative" bind:this={root}>
  <button
    type="button"
    class="flex w-full items-center gap-2.5 rounded-md border border-sidebar-border bg-sidebar-accent px-2 py-1.5 text-start outline-none hover:border-nav-label focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
    aria-haspopup="menu"
    aria-expanded={open}
    aria-controls={`${uid}-menu`}
    aria-label={`${m.open}: ${session.business?.name ?? ""}`}
    onclick={() => (open = !open)}
  >
    <span class="grid size-8 shrink-0 place-items-center rounded-md bg-logo font-wordmark text-[13px] font-semibold text-sidebar" aria-hidden="true">
      {initials(session.business?.name ?? "")}
    </span>
    <span class="grid min-w-0 flex-1">
      <span class="truncate text-[14px] font-medium text-white" data-testid="business-name">{session.business?.name ?? ""}</span>
      {#if session.business}<span class="truncate text-xs text-nav-text-2">{roles[session.business.role]}</span>{/if}
    </span>
    <CaretUpDownIcon class="size-4 shrink-0 text-nav-text-2" aria-hidden="true" />
  </button>

  {#if open}
    <div
      id={`${uid}-menu`}
      role="menu"
      aria-label={m.label}
      class="absolute inset-x-0 top-full z-50 mt-1.5 grid gap-0.5 rounded-lg border border-border bg-popover p-1 text-popover-foreground shadow-float"
    >
      <p class="px-2 pt-1.5 pb-1 text-xs text-muted-foreground">{m.label}</p>
      {#each session.businesses as business (business.id)}
        {@const current = business.id === session.businessId}
        <button
          type="button"
          role="menuitemradio"
          aria-checked={current}
          class="flex items-center gap-2.5 rounded-md px-2 py-1.5 text-start text-[14px] outline-none hover:bg-accent focus-visible:bg-accent"
          onclick={() => choose(business.id)}
          data-testid="business-option"
          data-business-id={business.id}
        >
          <span class="grid size-6 shrink-0 place-items-center rounded-sm bg-secondary text-[11px] font-semibold" aria-hidden="true">{initials(business.name)}</span>
          <span class="grid min-w-0 flex-1">
            <span class="truncate">{business.name}</span>
            <span class="text-xs text-muted-foreground">{roles[business.role]}</span>
          </span>
          {#if current}<CheckIcon class="size-4 text-primary-strong" aria-hidden="true" />{/if}
        </button>
      {/each}
      <div class="my-0.5 border-t border-border-2"></div>
      <a
        role="menuitem"
        href="/mulai?baru=1"
        class="flex items-center gap-2.5 rounded-md px-2 py-1.5 text-[14px] text-primary-strong outline-none hover:bg-accent focus-visible:bg-accent"
        onclick={() => (open = false)}
      >
        <PlusIcon class="size-4" aria-hidden="true" />{m.add}
      </a>
    </div>
  {/if}
</div>
