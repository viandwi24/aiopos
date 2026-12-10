<script lang="ts">
// Password reset with a code: step 1 asks for the phone or email (the server always answers 202, so the
// screen never says whether an account exists), step 2 takes the code and the new password. Every session
// of the account ends; the person signs in again.
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { onMount } from "svelte";
import { messages, text } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { AuthApi } from "#lib/auth/api.js";
import { fill } from "#lib/catalog/text.js";
import { onboardingProblemText } from "#lib/onboarding/errors.js";
import OtpInput from "#lib/onboarding/otp-input.svelte";
import { clearPending, type Pending, readPending, savePending } from "#lib/onboarding/pending.js";
import {
  contactKind,
  otpError,
  passwordError,
  resendLeft,
  serverFieldErrors,
} from "#lib/onboarding/rules.js";
import ShowPassword from "#lib/onboarding/show-password.svelte";
import { goto } from "$app/navigation";

const m = messages.onboarding.forgot;
const v = messages.onboarding.validation;
const api = new AuthApi(makeApiClient());

let pending = $state<Pending | null>(null);
let contact = $state("");
let contactError = $state<string | undefined>();
let code = $state("");
let codeError = $state<string | undefined>();
let password = $state("");
let showPassword = $state(false);
let passwordErr = $state<string | undefined>();
let formError = $state<string | null>(null);
let busy = $state(false);
let now = $state(Date.now());
const left = $derived(pending ? resendLeft(pending.sentAt, now) : 0);

onMount(() => {
  pending = readPending("reset");
  const tick = setInterval(() => (now = Date.now()), 1000);
  return () => clearInterval(tick);
});

async function send(event?: SubmitEvent) {
  event?.preventDefault();
  if (busy) return;
  formError = null;
  const login = pending?.login ?? contact.trim();
  contactError =
    login === "" ? v.contactRequired : contactKind(login) === null ? v.contactInvalid : undefined;
  if (contactError) return;
  busy = true;
  const sent = await api.forgotPassword(login);
  busy = false;
  if (!sent.ok) {
    formError = onboardingProblemText(sent.problem);
    return;
  }
  pending = {
    purpose: "reset",
    login,
    hint: sent.data.contact_hint ?? null,
    sentAt: Date.now(),
    expiresInSeconds: sent.data.expires_in_seconds,
  };
  savePending(pending);
  now = Date.now();
}

async function reset(event: SubmitEvent) {
  event.preventDefault();
  if (!pending || busy) return;
  formError = null;
  codeError = otpError(code);
  passwordErr = passwordError(password);
  if (codeError || passwordErr) return;
  busy = true;
  const done = await api.resetPassword(pending.login, code, password);
  busy = false;
  if (!done.ok) {
    const { fields, rest } = serverFieldErrors(done.problem, {
      code: "code",
      new_password: "password",
    } as const);
    codeError = fields.code;
    passwordErr = fields.password;
    formError =
      rest.length > 0 || (!fields.code && !fields.password) ? onboardingProblemText(done.problem) : null;
    return;
  }
  clearPending();
  // Every session of the account is gone now, this tab's included.
  session.clear();
  await goto("/masuk?reset=1");
}

function otherContact() {
  clearPending();
  pending = null;
  code = "";
  password = "";
  formError = null;
}
</script>

<svelte:head>
  <title>{m.title} · {text("{name}")}</title>
</svelte:head>

<main class="grid gap-6">
  {#if !pending}
    <header class="grid gap-1">
      <p class="font-wordmark text-[15px] font-semibold lg:hidden">{text("{name}")}</p>
      <h1 class="text-[26px] font-medium tracking-[-0.6px]">{m.title}</h1>
      <p class="text-foreground-2">{m.lead}</p>
    </header>
    <form class="grid gap-4" onsubmit={send} novalidate>
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}
      <Field label={m.contact} error={contactError} autocomplete="username" inputmode="email" required bind:value={contact} />
      <Button type="submit" disabled={busy}>{busy ? m.sending : m.send}</Button>
    </form>
  {:else}
    <header class="grid gap-1">
      <p class="font-wordmark text-[15px] font-semibold lg:hidden">{text("{name}")}</p>
      <h1 class="text-[26px] font-medium tracking-[-0.6px]">{m.resetTitle}</h1>
      <p class="text-foreground-2">{pending.hint ? fill(m.resetLead, { contact: pending.hint }) : m.resetLeadUnknown}</p>
    </header>
    <form class="grid gap-4" onsubmit={reset} novalidate>
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}
      <OtpInput label={m.code} bind:value={code} error={codeError} disabled={busy} />
      <Field label={m.newPassword} type={showPassword ? "text" : "password"} error={passwordErr} hint={messages.onboarding.register.passwordHint} autocomplete="new-password" required bind:value={password} />
      <ShowPassword bind:shown={showPassword} />
      <Button type="submit" disabled={busy}>{busy ? m.saving : m.save}</Button>
    </form>
    <div class="grid justify-items-center gap-1 text-[14px]">
      {#if left > 0}
        <p class="text-muted-foreground">{fill(messages.onboarding.verify.resendIn, { n: left })}</p>
      {:else}
        <Button variant="link" class="text-primary-strong" disabled={busy} onclick={() => send()}>{messages.onboarding.verify.resend}</Button>
      {/if}
      <Button variant="link" class="text-muted-foreground" onclick={otherContact}>{m.otherContact}</Button>
    </div>
  {/if}
  <a href="/masuk" class="justify-self-center text-[14px] text-primary-strong hover:text-primary-hover">{m.back}</a>
</main>
