<script lang="ts">
// Langganan (docs/specs/billing.md): the plan, usage against its limits, trials, modules to try or activate and the
// invoices. Every figure and every "can I?" comes from the server; the screen only draws it. Prices are the server's:
// an unset one reads "Harga belum ditetapkan" and its button stays off.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { onMount } from "svelte";
import { messages } from "#lib";
import { session } from "#lib/api/session.svelte.js";
import { billingStore as store } from "#lib/billing/instance.js";
import {
  daysLeftText,
  dayText,
  moduleActionLabel,
  moduleLine,
  modulePriceText,
  planPriceText,
  usageRows,
} from "#lib/billing/summary.js";
import { fill } from "#lib/catalog/text.js";
import { modulesStore } from "#lib/platform/instance.js";
import { moduleInfo } from "#lib/platform/summary.js";
import PageHeader from "#lib/ui/page-header.svelte";
import Panel from "#lib/ui/panel.svelte";

const m = messages.billing;

let refused = $state<{ key: string; text: string } | null>(null);

onMount(() => {
  void store.load();
});

const o = $derived(store.overview);
const growPriceSet = $derived(o !== null && (o.plan.price_per_outlet ?? null) !== null);
const canManage = $derived(session.can("billing.manage"));

async function act(key: string, done: string, call: Parameters<typeof store.run>[1]) {
  refused = null;
  const text = await store.run(key, call);
  if (text !== null) {
    refused = { key, text };
    return;
  }
  toast.success(done);
  // A module may have changed: the menu and the home cards follow.
  void modulesStore.load();
}

function statusVariant(s: string) {
  return s === "paid" ? "success" : s === "issued" ? "default" : "secondary";
}
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid max-w-3xl gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />

  {#if store.error}
    <div class="grid gap-3" role="alert">
      <p>{m.failed} {store.error}</p>
      <Button variant="outline" class="w-fit" onclick={() => void store.load()}>{m.retry}</Button>
    </div>
  {:else if o === null}
    <div class="grid gap-2" aria-label={m.loading}>
      <Skeleton class="h-24 w-full" />
      <Skeleton class="h-32 w-full" />
    </div>
  {:else}
    {#if !o.enforced}
      <p class="rounded-xl border border-border bg-card px-4 py-3 text-sm text-foreground-2" data-testid="billing-not-enforced">{m.enforce.off}</p>
    {/if}

    <Panel title={m.plan.title} testid="billing-plan">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="grid gap-0.5">
          <p class="text-lg font-medium" data-testid="plan-name">{m.plan.states[o.plan.state]}</p>
          <p class="text-sm text-foreground-2">
            {o.plan.key === "free" ? m.plan.freeAbout : o.plan.state === "unmetered" ? m.plan.unmeteredAbout : m.plan.growAbout}
          </p>
          {#if o.plan.state === "trial" && o.plan.trial_ends_at}
            <p class="text-sm" data-testid="plan-trial">
              {fill(m.plan.trialUntil, { date: dayText(o.plan.trial_ends_at) })} · {daysLeftText(o.plan.trial_days_left)}
            </p>
          {:else if o.plan.state === "paid" && o.plan.paid_until}
            <p class="text-sm">{fill(m.plan.paidUntil, { date: dayText(o.plan.paid_until) })}</p>
          {/if}
          {#if o.plan.state !== "unmetered"}
            <p class="text-sm text-muted-foreground" data-testid="plan-price">{planPriceText(o.plan.price_per_outlet ?? null)}</p>
          {/if}
        </div>
        <div class="flex flex-wrap items-center gap-2">
          {#if o.plan.can_trial}
            <Button
              variant="outline"
              disabled={store.working !== null || !canManage}
              onclick={() => act("plan", m.plan.started, (api) => api.startPlanTrial())}
            >{store.working === "plan" ? m.plan.trying : fill(m.plan.tryButton, { days: o.plan.trial_days })}</Button>
          {/if}
          {#if o.plan.can_checkout}
            <Button
              disabled={store.working !== null || !canManage || !growPriceSet}
              onclick={() => act("plan", m.invoices.created, (api) => api.checkoutPlan())}
            >{store.working === "plan" ? m.plan.working : o.plan.state === "paid" ? m.plan.renew : m.plan.subscribe}</Button>
          {/if}
        </div>
      </div>
      {#if !growPriceSet && o.plan.can_checkout}
        <p class="text-xs text-muted-foreground">{m.plan.priceUnsetHint}</p>
      {/if}
      {#if refused?.key === "plan"}
        <Alert variant="destructive" role="alert"><AlertDescription>{refused.text}</AlertDescription></Alert>
      {/if}
    </Panel>

    <Panel title={m.usage.title} testid="billing-usage">
      <ul class="grid gap-3">
        {#each usageRows(o) as r (r.id)}
          <li class="grid gap-1" data-testid="usage-row" data-id={r.id}>
            <div class="flex items-center justify-between gap-3 text-sm">
              <span>{r.label}</span>
              <span class={r.over ? "font-medium text-destructive-text" : "text-foreground-2"}>{r.text}</span>
            </div>
            {#if r.percent !== null}
              <div class="h-1.5 overflow-hidden rounded-full bg-muted" role="progressbar" aria-valuenow={r.percent} aria-valuemin={0} aria-valuemax={100} aria-label={r.label}>
                <div class={r.over || r.percent >= 100 ? "h-full bg-warning" : "h-full bg-primary"} style:width="{r.percent}%"></div>
              </div>
            {/if}
          </li>
        {/each}
      </ul>
      {#if usageRows(o).some((r) => r.over)}
        <p class="text-xs text-muted-foreground">{m.usage.over}</p>
      {/if}
      <p class="text-xs text-muted-foreground">{m.usage.footnote}</p>
    </Panel>

    <Panel title={m.modules.title} description={m.modules.lead} testid="billing-modules">
      <a href="/admin/modul" class="w-fit text-sm font-medium text-primary-strong hover:text-primary-hover" data-testid="billing-to-modules">{m.modules.manage}</a>
      {#if o.modules.length === 0}
        <p class="text-sm text-foreground-2">{m.modules.empty}</p>
      {:else}
        <ul class="grid gap-3">
          {#each o.modules as item (item.key)}
            {@const info = moduleInfo(item.key, item.name)}
            {@const label = moduleActionLabel(item)}
            {@const line = moduleLine(item)}
            <li class="grid gap-1.5 border-t border-border pt-3 first:border-t-0 first:pt-0" data-testid="billing-module" data-key={item.key}>
              <div class="flex flex-wrap items-center justify-between gap-3">
                <div class="grid gap-0.5">
                  <p class="font-medium">{info.name}</p>
                  <p class="text-xs text-muted-foreground">{modulePriceText(item.price ?? null)}</p>
                </div>
                <div class="flex items-center gap-3">
                  <Badge variant={item.status === "disabled" ? "secondary" : "success"}>{m.modules.status[item.status]}</Badge>
                  {#if item.action === "trial"}
                    <!-- Switching on is done in one place only: the Modul page (its first switch-on is the trial). -->
                    <Button variant="outline" href="/admin/modul">{m.modules.toModules}</Button>
                  {:else if label !== null}
                    <Button
                      disabled={store.working !== null || !canManage || (item.price ?? null) === null}
                      onclick={() => act(item.key, m.invoices.created, (api) => api.checkoutModule(item.key))}
                    >{store.working === item.key ? m.modules.working : label}</Button>
                  {/if}
                </div>
              </div>
              {#if line}
                <p class="text-xs text-muted-foreground">
                  {line}{#if item.status === "trial"} · {daysLeftText(item.trial_days_left)}{/if}
                </p>
              {/if}
              {#if refused?.key === item.key}
                <Alert variant="destructive" role="alert"><AlertDescription>{refused.text}</AlertDescription></Alert>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
    </Panel>

    {#if (o.bundles?.length ?? 0) > 0}
      <Panel title={m.bundles.title} description={m.bundles.lead} testid="billing-bundles">
        <ul class="grid divide-y divide-border-2">
          {#each o.bundles ?? [] as b (b.months)}
            <li class="flex flex-wrap items-center justify-between gap-2 py-2 text-sm">
              <span class="font-medium">{fill(m.bundles.months, { n: b.months })}</span>
              <span class="text-foreground-2">{fill(m.bundles.discount, { pct: String(b.discount_bp / 100).replace(".", ",") })}</span>
              {#if b.quote}
                <span class="tabular-nums">{formatIDR(b.quote.total)} <span class="text-xs text-muted-foreground">{fill(m.bundles.perMonth, { amount: formatIDR(b.quote.per_month) })}</span></span>
              {/if}
            </li>
          {/each}
        </ul>
      </Panel>
    {/if}

    <Panel title={m.invoices.title} testid="billing-invoices">
      {#if o.invoices.length === 0}
        <p class="text-sm text-foreground-2" data-testid="invoices-empty">{m.invoices.empty}</p>
      {:else}
        <ul class="grid gap-3">
          {#each o.invoices as inv (inv.id)}
            <li class="grid gap-1.5 border-t border-border pt-3 first:border-t-0 first:pt-0" data-testid="invoice-row" data-status={inv.status}>
              <div class="flex flex-wrap items-center justify-between gap-3">
                <div class="grid gap-0.5">
                  <p class="font-medium">{inv.subject_name}{#if inv.outlets} · {fill(m.invoices.outlets, { n: inv.outlets })}{/if}</p>
                  <p class="text-xs text-muted-foreground">
                    {inv.number} · {fill(m.invoices.issuedOn, { date: dayText(inv.issued_at) })}{#if inv.paid_at} · {fill(m.invoices.paidOn, { date: dayText(inv.paid_at) })}{/if}
                  </p>
                </div>
                <div class="flex flex-wrap items-center gap-3">
                  <span class="font-medium tabular-nums">{formatIDR(inv.amount)}</span>
                  <Badge variant={statusVariant(inv.status)}>{m.invoices.status[inv.status]}</Badge>
                  {#if inv.status === "issued"}
                    {#if o.simulator}
                      <Button
                        size="sm"
                        disabled={store.working !== null || !canManage}
                        title={m.invoices.markHint}
                        onclick={() => act(inv.id, m.invoices.paid, (api) => api.simulatePay(inv.id))}
                      >{store.working === inv.id ? m.invoices.marking : m.invoices.markPaid}</Button>
                    {/if}
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={store.working !== null || !canManage}
                      onclick={() => act(inv.id, m.invoices.voided, (api) => api.voidInvoice(inv.id))}
                    >{store.working === inv.id ? m.invoices.voiding : m.invoices.void}</Button>
                  {/if}
                </div>
              </div>
              {#if refused?.key === inv.id}
                <Alert variant="destructive" role="alert"><AlertDescription>{refused.text}</AlertDescription></Alert>
              {/if}
            </li>
          {/each}
        </ul>
        {#if o.simulator}
          <p class="text-xs text-muted-foreground">{m.invoices.markHint}</p>
        {:else if o.provider === ""}
          <p class="text-xs text-muted-foreground">{m.invoices.noProvider}</p>
        {/if}
      {/if}
    </Panel>

    {#if o.unmatched_payments.length > 0}
      <Panel title={m.unmatched.title} description={m.unmatched.lead} testid="billing-unmatched">
        <ul class="grid gap-3">
          {#each o.unmatched_payments as u (u.id)}
            <li class="flex flex-wrap items-center justify-between gap-3 border-t border-border pt-3 first:border-t-0 first:pt-0" data-testid="unmatched-row" data-reason={u.reason}>
              <div class="grid gap-0.5">
                <p class="font-medium">{m.unmatched.reason[u.reason]}</p>
                <p class="text-xs text-muted-foreground">{fill(m.unmatched.line, { number: u.invoice_number, paid: dayText(u.paid_at), invoice: formatIDR(u.invoice_amount) })}</p>
              </div>
              <span class="font-medium tabular-nums">{formatIDR(u.amount)}</span>
            </li>
          {/each}
        </ul>
      </Panel>
    {/if}
  {/if}
</main>
