<script lang="ts">
// The code step of sign-up (US-010): six digits, resend after 60 seconds (docs/ux/flows.md F1). A right
// code opens the session, so the next stop is "Buat usaha" (or the admin when the account already has one).
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { toast } from "@pos/ui/ui/sonner";
import { onMount } from "svelte";
import { messages, text } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { AuthApi } from "#lib/auth/api.js";
import { fill } from "#lib/catalog/text.js";
import { onboardingProblemText } from "#lib/onboarding/errors.js";
import OtpInput from "#lib/onboarding/otp-input.svelte";
import { clearPending, type Pending, readPending, savePending } from "#lib/onboarding/pending.js";
import { otpError, resendLeft } from "#lib/onboarding/rules.js";
import { goto } from "$app/navigation";

const m = messages.onboarding.verify;
const api = new AuthApi(makeApiClient());

let pending = $state<Pending | null>(null);
let ready = $state(false);
let code = $state("");
let error = $state<string | undefined>();
let formError = $state<string | null>(null);
let busy = $state(false);
let resending = $state(false);
let now = $state(Date.now());
const left = $derived(pending ? resendLeft(pending.sentAt, now) : 0);

onMount(() => {
  pending = readPending("verify");
  ready = true;
  const tick = setInterval(() => (now = Date.now()), 1000);
  return () => clearInterval(tick);
});

async function verify(event?: SubmitEvent) {
  event?.preventDefault();
  if (!pending || busy) return;
  formError = null;
  error = otpError(code);
  if (error) return;
  busy = true;
  const done = await api.verifyOtp(pending.login, code);
  if (!done.ok) {
    busy = false;
    formError = onboardingProblemText(done.problem);
    code = "";
    return;
  }
  const who = await api.session();
  busy = false;
  if (!who.ok) {
    formError = onboardingProblemText(who.problem);
    return;
  }
  session.apply(who.data);
  clearPending();
  toast.success(m.verified);
  await goto(who.data.businesses.length === 0 ? "/mulai" : "/admin");
}

async function resend() {
  if (!pending || resending || left > 0) return;
  resending = true;
  formError = null;
  const sent = await api.requestOtp(pending.login);
  resending = false;
  if (!sent.ok) {
    formError = onboardingProblemText(sent.problem);
    return;
  }
  pending = {
    ...pending,
    hint: sent.data.contact_hint ?? pending.hint,
    sentAt: Date.now(),
    expiresInSeconds: sent.data.expires_in_seconds,
  };
  savePending(pending);
  now = Date.now();
  toast.success(m.resent);
}
</script>

<svelte:head>
  <title>{m.title} · {text("{name}")}</title>
</svelte:head>

<main class="grid gap-6">
  <header class="grid gap-1">
    <p class="font-wordmark text-[15px] font-semibold lg:hidden">{text("{name}")}</p>
    <h1 class="text-[26px] font-medium tracking-[-0.6px]">{m.title}</h1>
    {#if pending}
      <p class="text-foreground-2">
        {pending.hint ? fill(m.lead, { contact: pending.hint }) : m.leadUnknown}
        <span class="text-muted-foreground">{fill(m.validFor, { n: Math.max(1, Math.round(pending.expiresInSeconds / 60)) })}</span>
      </p>
    {/if}
  </header>

  {#if ready && !pending}
    <Alert role="status">
      <AlertDescription class="grid gap-3">
        {m.noPending}
        <span class="flex gap-2">
          <Button size="sm" href="/daftar">{m.toRegister}</Button>
          <Button size="sm" variant="outline" href="/masuk">{messages.auth.login.submit}</Button>
        </span>
      </AlertDescription>
    </Alert>
  {:else if pending}
    <form class="grid gap-4" onsubmit={verify} novalidate>
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}
      <OtpInput label={m.code} bind:value={code} {error} disabled={busy} oncomplete={() => void verify()} />
      <Button type="submit" disabled={busy}>{busy ? m.submitting : m.submit}</Button>
    </form>

    <div class="grid justify-items-center gap-2 text-[14px]">
      {#if left > 0}
        <p class="text-muted-foreground" data-testid="resend-wait">{fill(m.resendIn, { n: left })}</p>
      {:else}
        <Button variant="link" class="text-primary-strong" disabled={resending} onclick={resend}>{m.resend}</Button>
      {/if}
      <p class="text-muted-foreground">
        {m.wrongContact} <a href="/daftar" class="font-medium text-primary-strong hover:text-primary-hover">{m.changeContact}</a>
      </p>
    </div>
  {/if}
</main>
