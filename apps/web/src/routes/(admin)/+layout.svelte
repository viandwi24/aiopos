<script lang="ts">
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetTitle } from "@pos/ui/ui/sheet";
import ListIcon from "phosphor-svelte/lib/List";
import StorefrontIcon from "phosphor-svelte/lib/Storefront";
import WarningIcon from "phosphor-svelte/lib/Warning";
import { untrack } from "svelte";
import { messages, text } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { AuthApi } from "#lib/auth/api.js";
import { billingStore } from "#lib/billing/instance.js";
import TrialBanner from "#lib/billing/trial-banner.svelte";
import { fill } from "#lib/catalog/text.js";
import { refundAttention } from "#lib/piti/attention.svelte.js";
import { modulesStore } from "#lib/platform/instance.js";
import { businessStore } from "#lib/shell/instance.js";
import { currentItem } from "#lib/shell/nav.js";
import SidebarContent from "#lib/shell/sidebar-content.svelte";
import { goto, invalidateAll } from "$app/navigation";
import { page } from "$app/state";
import type { LayoutProps } from "./$types";

let { children, data }: LayoutProps = $props();
const a = messages.auth;
const m = messages.shell;

let leaving = $state(false);
let drawer = $state(false);

// Which modules are on decides which cards the home page shows; the business details give the time zone and
// outlets. Both are read for the chosen business and again when another one is chosen; until then (or when a
// read fails) the frame shows less, never another business's data.
$effect(() => {
  const business = session.businessId;
  if (business === null || data.failure) return;
  // The stores read and write their own state; only the business above may re-run this.
  untrack(() => {
    modulesStore.reset();
    void modulesStore.load();
    businessStore.reset();
    void businessStore.load();
    // Only the owner reads the subscription; for everyone else the banner stays empty.
    billingStore.reset();
    if (session.can("billing.manage")) void billingStore.load();
    // Only the owner reads Piti refunds (settings.manage); the badge on "Pembayaran digital" stays empty for others.
    refundAttention.reset();
    if (session.can("settings.manage")) void refundAttention.load();
  });
});

const here = $derived(currentItem(page.url.pathname));

const scope = $derived.by(() => {
  if (!businessStore.outletsKnown) return null;
  const outlets = businessStore.outlets;
  if (outlets.length === 1) return outlets[0]?.name ?? null;
  return outlets.length > 1 ? fill(m.outletScope.some, { n: outlets.length }) : null;
});

async function signOut() {
  leaving = true;
  // The cookie is cleared by the API; if it cannot be reached the tab still forgets the session.
  await new AuthApi(makeApiClient()).logout();
  session.clear();
  modulesStore.reset();
  businessStore.reset();
  billingStore.reset();
  refundAttention.reset();
  leaving = false;
  drawer = false;
  await goto("/masuk");
}
</script>

<!-- Back office: dark navigation (DESIGN 2.4) beside a dense work area; a drawer on a phone (DESIGN 5). -->
<div class="min-h-dvh bg-background lg:grid lg:grid-cols-[232px_1fr]">
  <aside class="sticky top-0 hidden h-dvh bg-sidebar text-sidebar-foreground lg:block">
    <SidebarContent {leaving} onsignout={signOut} />
  </aside>

  <Sheet bind:open={drawer}>
    <SheetContent side="left" class="w-[272px] max-w-[85vw] border-sidebar-border bg-sidebar p-0 text-sidebar-foreground" showCloseButton={false}>
      <SheetTitle class="sr-only">{messages.admin.navLabel}</SheetTitle>
      <SidebarContent {leaving} onsignout={signOut} onnavigate={() => (drawer = false)} />
    </SheetContent>
  </Sheet>

  <div class="flex min-w-0 flex-col">
    <header class="sticky top-0 z-30 flex h-14 items-center gap-3 border-b border-border bg-background px-4 sm:px-6">
      <Button variant="ghost" size="icon-sm" class="lg:hidden" aria-label={m.menu} onclick={() => (drawer = true)}>
        <ListIcon class="size-5" aria-hidden="true" />
      </Button>
      <p class="font-wordmark text-[15px] font-semibold lg:hidden">{text("{name}")}</p>
      <nav aria-label={m.breadcrumb} class="hidden min-w-0 items-center gap-2 text-[13px] lg:flex">
        <span class="truncate text-muted-foreground">{session.business?.name ?? ""}</span>
        {#if here}
          <span class="text-disabled-text" aria-hidden="true">/</span>
          <span class="truncate font-medium" aria-current="page">{here.label}</span>
        {/if}
      </nav>
      {#if scope}
        <span
          class="ms-auto inline-flex h-7 max-w-[50%] items-center gap-1.5 rounded-md border border-border bg-card px-2.5 text-[13px] text-foreground-2"
          title={m.outletScope.label}
          data-testid="outlet-scope"
        >
          <StorefrontIcon class="size-3.5 shrink-0" aria-hidden="true" />
          <span class="sr-only">{m.outletScope.label}:</span>
          <span class="truncate">{scope}</span>
        </span>
      {/if}
    </header>

    <div class="mx-auto w-full max-w-[1200px] flex-1 px-4 py-5 sm:px-6 sm:py-6">
      {#if data.failure}
        <div class="mx-auto grid max-w-md justify-items-center gap-3 rounded-xl border border-border bg-card p-8 text-center" role="alert">
          <span class="grid size-11 place-items-center rounded-lg bg-destructive-soft text-destructive-text" aria-hidden="true">
            <WarningIcon class="size-5" />
          </span>
          <p>{a.gate.failed} {data.failure}</p>
          <Button variant="outline" onclick={() => invalidateAll()}>{a.gate.retry}</Button>
        </div>
      {:else}
        <TrialBanner />
        <!-- Another business means other data: the page starts again. -->
        {#key session.businessId}
          {@render children()}
        {/key}
      {/if}
    </div>
  </div>
</div>
