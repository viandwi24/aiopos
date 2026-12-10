<script lang="ts">
// A-01 sign-up (US-010, CORE-01): name, phone or email, password. The server sends a 6-digit code and the
// account can only sign in after it is verified on the next page.
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { messages, text } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { AuthApi } from "#lib/auth/api.js";
import { onboardingProblemText } from "#lib/onboarding/errors.js";
import { savePending } from "#lib/onboarding/pending.js";
import {
  type RegisterErrors,
  type RegisterForm,
  registerBody,
  serverFieldErrors,
  validateRegister,
} from "#lib/onboarding/rules.js";
import ShowPassword from "#lib/onboarding/show-password.svelte";
import { goto } from "$app/navigation";

const m = messages.onboarding.register;
const api = new AuthApi(makeApiClient());

let form = $state<RegisterForm>({ fullName: "", contact: "", password: "" });
let showPassword = $state(false);
let errors = $state<RegisterErrors>({});
let formError = $state<string | null>(null);
let exists = $state(false);
let busy = $state(false);

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  formError = null;
  exists = false;
  errors = validateRegister(form);
  if (Object.keys(errors).length > 0) return;

  busy = true;
  const body = registerBody(form);
  const result = await api.register(body);
  busy = false;
  if (!result.ok) {
    if (result.problem.code === "account_exists") {
      // "Nomor sudah terdaftar" offers Masuk and Lupa password instead of a second account (CORE-01, F1).
      exists = true;
      return;
    }
    const { fields, rest } = serverFieldErrors(result.problem, {
      full_name: "fullName",
      phone: "contact",
      email: "contact",
      password: "password",
    } as const);
    errors = fields;
    formError =
      rest.length > 0
        ? rest.join(" ")
        : Object.keys(fields).length > 0
          ? null
          : onboardingProblemText(result.problem);
    return;
  }
  savePending({
    purpose: "verify",
    login: body.phone ?? body.email ?? form.contact.trim(),
    hint: result.data.contact_hint ?? null,
    sentAt: Date.now(),
    expiresInSeconds: result.data.expires_in_seconds,
  });
  form.password = "";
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

  <form class="grid gap-4" onsubmit={submit} novalidate>
    {#if exists}
      <Alert role="alert" class="border-brand-soft-border bg-brand-soft" data-testid="register-exists">
        <AlertDescription class="grid gap-2 text-brand-soft-text">
          <span class="font-semibold">{m.exists}</span>
          <span class="flex flex-wrap gap-2">
            <Button size="sm" href="/masuk">{m.existsLogin}</Button>
            <Button size="sm" variant="outline" href="/lupa-password">{m.existsForgot}</Button>
          </span>
        </AlertDescription>
      </Alert>
    {/if}
    {#if formError}
      <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
    {/if}
    <Field label={m.fullName} hint={m.fullNameHint} error={errors.fullName} autocomplete="name" required bind:value={form.fullName} />
    <Field
      label={m.contact}
      hint={m.contactHint}
      error={errors.contact}
      autocomplete="username"
      inputmode="email"
      required
      bind:value={form.contact}
    />
    <Field
      label={m.password}
      hint={m.passwordHint}
      type={showPassword ? "text" : "password"}
      error={errors.password}
      autocomplete="new-password"
      required
      bind:value={form.password}
    />
    <ShowPassword bind:shown={showPassword} />
    <Button type="submit" disabled={busy}>{busy ? m.submitting : m.submit}</Button>
  </form>

  <p class="text-center text-[14px] text-foreground-2">
    {m.haveAccount} <a href="/masuk" class="font-medium text-primary-strong hover:text-primary-hover">{m.toLogin}</a>
  </p>
</main>
