<script lang="ts">
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { messages, text } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { AuthApi, loginProblemText } from "#lib/auth/api.js";
import { safeNext } from "#lib/auth/next.js";
import { problemText } from "#lib/catalog/errors.js";
import { onboardingProblemText } from "#lib/onboarding/errors.js";
import { savePending } from "#lib/onboarding/pending.js";
import { goto } from "$app/navigation";
import { page } from "$app/state";

const m = messages.auth.login;

const api = new AuthApi(makeApiClient());

let identity = $state("");
let password = $state("");
let errors = $state<{ identity?: string; password?: string }>({});
let formError = $state<string | null>(null);
let notVerified = $state(false);
let busy = $state(false);
let sending = $state(false);
const resetDone = page.url.searchParams.get("reset") === "1";

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  formError = null;
  notVerified = false;
  errors = {
    ...(identity.trim() === "" ? { identity: m.identityRequired } : {}),
    ...(password === "" ? { password: m.passwordRequired } : {}),
  };
  if (errors.identity || errors.password) return;

  busy = true;
  try {
    const signedIn = await api.login(identity.trim(), password);
    if (!signedIn.ok) {
      formError = loginProblemText(signedIn.problem);
      notVerified = signedIn.problem.code === "account_not_verified";
      password = "";
      return;
    }
    // The cookie is set. The browser cannot read it, so ask who we are and take the CSRF token.
    const who = await api.session();
    if (!who.ok) {
      formError = problemText(who.problem);
      return;
    }
    session.apply(who.data);
    password = "";
    // Every admin screen lives inside a business; a new account makes its first one first.
    await goto(who.data.businesses.length === 0 ? "/mulai" : safeNext(page.url.searchParams.get("next")));
  } finally {
    busy = false;
  }
}

/** An account that never finished its code: send a new one and continue on the code page. */
async function verifyNow() {
  if (sending) return;
  sending = true;
  const login = identity.trim();
  const sent = await api.requestOtp(login);
  sending = false;
  if (!sent.ok) {
    formError = onboardingProblemText(sent.problem);
    return;
  }
  savePending({
    purpose: "verify",
    login,
    hint: sent.data.contact_hint ?? null,
    sentAt: Date.now(),
    expiresInSeconds: sent.data.expires_in_seconds,
  });
  await goto("/verifikasi");
}
</script>

<svelte:head>
  <title>{m.title} · {text("{name}")}</title>
</svelte:head>

<main class="grid gap-6">
  <header class="grid gap-1">
    <p class="font-wordmark text-[15px] font-semibold lg:hidden">{text("{name}")}</p>
    <h1 class="text-[26px] font-medium tracking-[-0.6px]">{m.title}</h1>
    <p class="text-foreground-2">{m.lead}</p>
  </header>

  {#if resetDone && !formError}
    <Alert role="status" class="border-success-border bg-success-soft text-success-text"><AlertDescription class="text-success-text">{m.resetDone}</AlertDescription></Alert>
  {/if}

  <form class="grid gap-4" onsubmit={submit} novalidate>
    {#if formError}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="grid gap-2">
          {formError}
          {#if notVerified}
            <Button type="button" size="sm" variant="outline" class="w-fit" disabled={sending} onclick={verifyNow}>
              {sending ? m.sendingCode : m.verifyNow}
            </Button>
          {/if}
        </AlertDescription>
      </Alert>
    {/if}
    <Field
      label={m.identity}
      hint={m.identityHint}
      error={errors.identity}
      autocomplete="username"
      inputmode="email"
      required
      bind:value={identity}
    />
    <div class="grid gap-1.5">
      <Field
        label={m.password}
        type="password"
        error={errors.password}
        autocomplete="current-password"
        required
        bind:value={password}
      />
      <a href="/lupa-password" class="justify-self-end text-[13px] text-primary-strong hover:text-primary-hover">{m.forgot}</a>
    </div>
    <Button type="submit" disabled={busy}>{busy ? m.submitting : m.submit}</Button>
  </form>

  <p class="text-center text-[14px] text-foreground-2">
    {m.noAccount} <a href="/daftar" class="font-medium text-primary-strong hover:text-primary-hover">{m.register}</a>
  </p>
</main>
