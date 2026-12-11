<script lang="ts">
// Pembayaran digital (QRIS), CORE-38, owner only (settings.manage): activate QRIS through Piti as a sub-merchant of
// the platform (stepper, status card), choose where QRIS goes, and the entry to the "Piti milik sendiri" module.
// Hiding the page is not the permission check: the server answers 403 to anyone else.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { type Merchant, PitiApi, type Verification } from "#lib/piti/api.js";
import DataForm from "#lib/piti/data-form.svelte";
import DocumentsForm from "#lib/piti/documents-form.svelte";
import { pitiProblemText } from "#lib/piti/errors.js";
import OwnEntry from "#lib/piti/own-entry.svelte";
import PayoutForm from "#lib/piti/payout-form.svelte";
import RefundsCard from "#lib/piti/refunds-card.svelte";
import RegisterForm from "#lib/piti/register-form.svelte";
import RouteCard from "#lib/piti/route-card.svelte";
import { activationState, moduleOn, stepper } from "#lib/piti/rules.js";
import StatusCard from "#lib/piti/status-card.svelte";
import Stepper from "#lib/piti/stepper.svelte";
import SubmitPanel from "#lib/piti/submit-panel.svelte";
import { modulesStore } from "#lib/platform/instance.js";
import { businessStore } from "#lib/shell/instance.js";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.piti;
const api = new PitiApi(makeApiClient(), () => session.businessId);

const allowed = $derived(session.can("settings.manage"));
let merchant = $state<Merchant | null>(null);
let verification = $state<Verification | null>(null);
let loadError = $state<string | null>(null);
let forbidden = $state(false);
let refreshing = $state(false);
let routeVersion = $state(0);
let loadedFor = $state<string | null>(null);

const tz = $derived(businessStore.timezone);
const activation = $derived(merchant ? activationState(merchant) : null);
const steps = $derived(merchant ? stepper(merchant, verification) : []);
// The forms are open while Piti has not taken the data (draft) or sent it back (rejected); afterwards only sending
// and signing remain.
const editing = $derived(activation === "draft" || activation === "rejected");
const closing = $derived(
  editing || activation === "submitted" || activation === "sign" || activation === "finishing",
);

async function loadVerification() {
  const v = await api.verification();
  if (v.ok) verification = v.data;
  else if (v.problem.status !== 404) loadError = pitiProblemText(v.problem);
}

async function load() {
  loadError = null;
  const r = await api.merchant();
  if (!r.ok) {
    if (r.problem.status === 403) forbidden = true;
    else loadError = pitiProblemText(r.problem);
    return;
  }
  merchant = r.data;
  if (r.data.registered) await loadVerification();
}

$effect(() => {
  const id = session.businessId;
  if (!id || !allowed || loadedFor === id) return;
  loadedFor = id;
  merchant = null;
  verification = null;
  void load();
});

async function refresh() {
  if (refreshing) return;
  refreshing = true;
  const r = await api.refresh();
  if (!r.ok) {
    refreshing = false;
    loadError = pitiProblemText(r.problem);
    return;
  }
  merchant = r.data;
  await loadVerification();
  refreshing = false;
  routeVersion += 1;
  toast.success(m.refreshed);
}

async function afterRegister(next: Merchant) {
  merchant = next;
  await loadVerification();
  routeVersion += 1;
}

/** A change to the data, documents or account: take Piti's new verification, and the merchant row (steps may move). */
async function afterChange(v: Verification) {
  verification = v;
  const r = await api.merchant();
  if (r.ok) merchant = r.data;
}
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid max-w-4xl gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />

  {#if !allowed}
    <Alert data-testid="piti-forbidden"><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else if forbidden}
    <Alert data-testid="piti-forbidden"><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else if loadError && !merchant}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {loadError}
        <Button size="sm" variant="outline" onclick={() => void load()}>{messages.common.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else if !merchant}
    <div class="grid gap-2" role="status" aria-label={m.loading}><Skeleton class="h-24 w-full" /><Skeleton class="h-40 w-full" /></div>
  {:else}
    <StatusCard {merchant} {verification} {tz} busy={refreshing} onrefresh={() => void refresh()} />
    {#if loadError}<Alert variant="destructive" role="alert"><AlertDescription>{loadError}</AlertDescription></Alert>{/if}

    {#if !merchant.configured}
      <Alert data-testid="piti-unavailable"><AlertDescription>{m.notConfigured}</AlertDescription></Alert>
    {:else if !merchant.registered}
      <RegisterForm
        {api}
        defaultName={session.business?.name ?? ""}
        defaultOwner={session.userName ?? ""}
        onregistered={(x) => void afterRegister(x)}
      />
    {:else}
      <Stepper {steps} />
      {#if editing}
        <DataForm {api} {verification} onsaved={(v) => void afterChange(v)} />
        <DocumentsForm {api} {verification} onsaved={(v) => void afterChange(v)} />
        <PayoutForm {api} {verification} onsaved={(v) => void afterChange(v)} />
      {/if}
      {#if closing}
        <SubmitPanel {api} {merchant} {verification} {tz} onsubmitted={(v) => void afterChange(v)} />
      {/if}
    {/if}

    <RouteCard {api} version={routeVersion} />
    <RefundsCard {api} />
    <OwnEntry on={moduleOn(modulesStore.items)} />
  {/if}
</main>
