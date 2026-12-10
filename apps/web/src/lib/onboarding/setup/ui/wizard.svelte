<script lang="ts">
// The quick-setup screen (CORE-37): loads the progress and the business, then shows the current step, the summary or
// the last screen. Only the owner reaches it (the server answers 403 to anyone else).
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { onMount } from "svelte";
import { messages } from "#lib";
import { goto } from "$app/navigation";
import { makeApiClient } from "../../../api/client.js";
import { session } from "../../../api/session.svelte.js";
import ReauthDialog from "../../../auth/reauth-dialog.svelte";
import { fill } from "../../../catalog/text.js";
import ConfirmDialog from "../../../ui/confirm-dialog.svelte";
import { SetupWizard, type Source } from "../state.svelte.js";
import DoneScreen from "./done-screen.svelte";
import StepFrame from "./step-frame.svelte";
import StepModules from "./step-modules.svelte";
import StepPayments from "./step-payments.svelte";
import StepScale from "./step-scale.svelte";
import StepSelling from "./step-selling.svelte";
import StepStaff from "./step-staff.svelte";
import StepSummary from "./step-summary.svelte";
import StepType from "./step-type.svelte";

let { source }: { source: Source } = $props();
const m = messages.setupUi;

const wizard = new SetupWizard(makeApiClient(), () => ({
  staff: session.can("staff.manage"),
  modules: session.can("module.manage"),
}));

let leaveOpen = $state(false);

// The top-centre toast ("Usaha ... siap." from /mulai) would sit on the page heading, so it goes when the wizard opens.
onMount(() => {
  toast.dismiss();
});

let started = false;
$effect(() => {
  if (started || session.businessId === null) return;
  started = true;
  void wizard.load(source);
});

$effect(() => {
  if (wizard.phase === "left") void goto("/admin");
});

async function leave() {
  leaveOpen = false;
  await wizard.skipAll();
}
</script>

<svelte:head><title>{m.title}</title></svelte:head>

<main class="mx-auto grid max-w-3xl gap-5" data-testid="setup-wizard">
  {#if wizard.phase !== "done"}
    <div class="flex flex-wrap items-center justify-between gap-2">
      <p class="font-medium text-[15px]">{m.title}</p>
      {#if wizard.phase === "ready" || wizard.phase === "applying"}
        <Button variant="ghost" size="sm" class="min-h-11" disabled={wizard.phase === "applying"} onclick={() => (leaveOpen = true)}>{m.skipAll}</Button>
      {/if}
    </div>
  {/if}

  {#if wizard.notice}
    <p class="rounded-lg border border-brand-soft-border bg-brand-soft px-3.5 py-2.5 text-[14px] text-brand-soft-text" role="status" data-testid="setup-notice">{wizard.notice}</p>
  {/if}
  {#if wizard.saveFailed}
    <p class="text-[13px] text-muted-foreground" role="status">{m.notSaved}</p>
  {/if}

  {#if wizard.phase === "loading"}
    <div class="grid gap-3" aria-label={m.loading} role="status">
      <Skeleton class="h-8 w-2/3" />
      <Skeleton class="h-24 w-full" />
      <Skeleton class="h-24 w-full" />
    </div>
  {:else if wizard.phase === "error"}
    <Alert variant="destructive" role="alert" data-testid="setup-error">
      <AlertDescription class="grid gap-2">
        {wizard.forbidden ? m.noAccess : fill(m.loadFailed, { why: wizard.loadError ?? "" })}
        {#if !wizard.forbidden}<Button size="sm" variant="outline" class="w-fit" onclick={() => wizard.load(source)}>{m.retryLoad}</Button>{/if}
      </AlertDescription>
    </Alert>
  {:else if wizard.phase === "done"}
    <DoneScreen {wizard} />
  {:else if wizard.phase !== "left"}
    {#if wizard.step === "type"}
      <StepFrame {wizard} art="step-type"><StepType {wizard} /></StepFrame>
    {:else if wizard.step === "scale"}
      <StepFrame {wizard} art="step-scale"><StepScale {wizard} /></StepFrame>
    {:else if wizard.step === "selling"}
      <StepFrame {wizard} art="step-selling"><StepSelling {wizard} /></StepFrame>
    {:else if wizard.step === "payments"}
      <StepFrame {wizard} art="step-payments"><StepPayments {wizard} /></StepFrame>
    {:else if wizard.step === "staff"}
      <StepFrame {wizard} art="step-staff"><StepStaff {wizard} /></StepFrame>
    {:else if wizard.step === "modules"}
      <StepFrame {wizard} art="step-modules"><StepModules {wizard} /></StepFrame>
    {:else}
      <StepFrame {wizard} art="step-summary"><StepSummary {wizard} /></StepFrame>
    {/if}
  {/if}
</main>

<ConfirmDialog bind:open={leaveOpen} title={m.skipAll} description={m.skipAllNote} confirmLabel={m.skipAll} onconfirm={leave} />
<ReauthDialog reauth={wizard.reauth} lead={m.summary.reauthAsk} />
