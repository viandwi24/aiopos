<script lang="ts">
// The one place to turn modules on or off. Langganan only links here. Grouped by category, every module has one line
// about it; the first switch-on is a free trial and the page says so before the button is pressed. While billing is
// not enforced (the pilot) it says plainly that everything is free.
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { onMount } from "svelte";
import { messages } from "#lib";
import { session } from "#lib/api/session.svelte.js";
import { billingStore } from "#lib/billing/instance.js";
import { modulePriceText } from "#lib/billing/summary.js";
import { fill } from "#lib/catalog/text.js";
import { modulesStore as store } from "#lib/platform/instance.js";
import ModuleCard from "#lib/platform/module-card.svelte";
import { groupModules, isExample, moduleInfo, trialText } from "#lib/platform/summary.js";
import { businessStore } from "#lib/shell/instance.js";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.platform.modules;

let refused = $state<{ key: string; text: string } | null>(null);

onMount(() => {
  // Prices and trial days are the owner's to read (billing.manage); for anyone else the page still works, without them.
  if (session.can("billing.manage")) void billingStore.load();
});

const overview = $derived(billingStore.overview);
const groups = $derived(groupModules(store.items, businessStore.current?.business_type));
const trialDays = $derived(overview?.plan.trial_days ?? null);

function billingOf(key: string) {
  return overview?.modules.find((b) => b.key === key) ?? null;
}

/** The sentence under a module that is off: what pressing the button starts, and what comes after. */
function offHint(key: string): string | null {
  const b = billingOf(key);
  if (overview === null || !overview.enforced || b === null) return null;
  if (b.action === "trial")
    return fill(m.thenPrice, { price: modulePriceText(b.price ?? null).toLowerCase() });
  return null;
}

function buttonLabel(key: string, on: boolean): string {
  if (on) return m.turnOff;
  const b = billingOf(key);
  if (overview?.enforced && b?.action === "trial") return fill(m.turnOnTrial, { days: b.trial_days });
  return m.turnOn;
}

async function switchTo(key: string, on: boolean) {
  refused = null;
  const text = await store.set(key, on);
  if (text !== null) {
    refused = { key, text };
    return;
  }
  toast.success(on ? m.switchedOn : m.switchedOff);
  if (session.can("billing.manage")) void billingStore.load();
}
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      {#if session.can("settings.manage")}
        <Button variant="outline" size="sm" href="/admin/atur-cepat?dari=modul" data-testid="open-setup">{messages.setupUi.entry.modules}</Button>
      {/if}
    {/snippet}
  </PageHeader>

  {#if store.error}
    <div class="grid gap-3" role="alert">
      <p>{store.error}</p>
      <Button variant="outline" class="w-fit" onclick={() => void store.load()}>{m.retry}</Button>
    </div>
  {:else if !store.loaded}
    <div class="grid gap-2" aria-label={m.loading}>
      <Skeleton class="h-16 w-full" />
      <Skeleton class="h-16 w-full" />
    </div>
  {:else if store.items.length === 0}
    <p class="rounded-xl border border-dashed border-input bg-card px-4 py-8 text-center text-foreground-2" data-testid="modules-empty">{m.empty}</p>
  {:else}
    {#if overview !== null && !overview.enforced}
      <p class="rounded-xl border border-border bg-card px-4 py-3 text-sm text-foreground-2" data-testid="modules-pilot-free">{m.pilotFree}</p>
    {:else}
      <p class="rounded-xl border border-border bg-card px-4 py-3 text-sm text-foreground-2" data-testid="modules-trial-rule">
        {trialDays !== null ? fill(m.trialRule, { days: trialDays }) : m.trialRuleUnknown}
        {#if session.can("billing.manage")}<a href="/admin/langganan" class="font-medium text-primary-strong hover:text-primary-hover">{m.toBilling}</a>{/if}
      </p>
    {/if}
    <div class="grid gap-5" data-testid="module-list">
      {#each groups as group (group.id)}
        <section class="grid gap-2" data-testid="module-group" data-group={group.id}>
          <h2 class="text-[13px] font-semibold text-foreground-2">{group.title}</h2>
          <ul class="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
            {#each group.items as item (item.key)}
              {@const info = moduleInfo(item.key, item.name)}
              {@const on = item.status !== "disabled"}
              <ModuleCard
                moduleKey={item.key}
                name={info.name}
                about={info.about}
                status={item.status}
                example={isExample(item.key)}
                notes={[on ? null : offHint(item.key), trialText(item)].filter((t): t is string => t !== null && t !== "")}
                buttonLabel={store.working === item.key ? (on ? m.turningOff : m.turningOn) : buttonLabel(item.key, on)}
                disabled={store.working !== null || !session.can("module.manage")}
                error={refused?.key === item.key ? refused.text : null}
                onToggle={() => switchTo(item.key, !on)}
              />
            {/each}
          </ul>
        </section>
      {/each}
    </div>
  {/if}
</main>
