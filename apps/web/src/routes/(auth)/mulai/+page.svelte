<script lang="ts">
// A-02 "Buat usaha" (US-011, CORE-01/02/03): name and type, nothing else. The business, its settings, the first
// outlet (made by the server) and the owner membership are one server transaction; the id is made here (UUIDv7)
// and is the Idempotency-Key, so a retry never makes a second business. The time zone is a guess with an "Ubah" link.
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { toast } from "@pos/ui/ui/sonner";
import { messages, text } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { refusalKept } from "#lib/api/result.js";
import { session } from "#lib/api/session.svelte.js";
import { AuthApi } from "#lib/auth/api.js";
import { fill } from "#lib/catalog/text.js";
import { uuidv7 } from "#lib/ids.js";
import { onboardingProblemText } from "#lib/onboarding/errors.js";
import {
  type BusinessErrors,
  type BusinessForm,
  guessZone,
  serverFieldErrors,
  validateBusiness,
  ZONES,
} from "#lib/onboarding/rules.js";
import TypePicker from "#lib/onboarding/type-picker.svelte";
import Select from "#lib/ui/select.svelte";
import { goto, invalidateAll } from "$app/navigation";
import type { PageProps } from "./$types";

let { data }: PageProps = $props();

const m = messages.onboarding.business;
const api = new AuthApi(makeApiClient());

let form = $state<BusinessForm>({
  name: "",
  type: "",
  timezone: guessZone(Intl.DateTimeFormat().resolvedOptions().timeZone),
});
let errors = $state<BusinessErrors>({});
let formError = $state<string | null>(null);
let busy = $state(false);
let zoneOpen = $state(false);
let id = uuidv7();

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  formError = null;
  errors = validateBusiness(form);
  if (Object.keys(errors).length > 0) return;

  busy = true;
  const name = form.name.trim();
  // No outlet in the body: the server makes the first one (named after the business, code derived).
  const created = await api.createBusiness({
    id,
    name,
    business_type: form.type as Exclude<BusinessForm["type"], "">,
    timezone: form.timezone,
  });
  if (!created.ok) {
    busy = false;
    // A refusal the server keeps under this key would answer the same next time: new input needs a new id.
    if (refusalKept(created.problem)) id = uuidv7();
    const { fields, rest } = serverFieldErrors(created.problem, {
      name: "name",
      business_type: "type",
      timezone: "timezone",
    } as const);
    errors = fields;
    formError =
      rest.length > 0 || Object.keys(fields).length === 0 ? onboardingProblemText(created.problem) : null;
    return;
  }
  // The new membership is in the session now; choose the new business before the admin opens.
  const who = await api.session();
  busy = false;
  if (who.ok) session.apply(who.data);
  session.choose(created.data.id);
  toast.success(fill(m.created, { name }));
  // A first business goes straight into the quick setup (CORE-37); it can be skipped there.
  await goto("/admin/atur-cepat?dari=daftar");
}

async function signOut() {
  await api.logout();
  session.clear();
  await goto("/masuk");
}
</script>

<svelte:head>
  <title>{data.first ? m.title : m.titleAnother} · {text("{name}")}</title>
</svelte:head>

<main class="grid gap-6">
  <header class="grid gap-1">
    <p class="font-wordmark text-[15px] font-semibold lg:hidden">{text("{name}")}</p>
    <h1 class="text-[26px] font-medium tracking-[-0.6px]">{data.first ? m.title : m.titleAnother}</h1>
    <p class="text-foreground-2">{m.lead}</p>
  </header>

  {#if data.failure}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="grid gap-2">
        {data.failure}
        <Button size="sm" variant="outline" class="w-fit" onclick={() => invalidateAll()}>{messages.auth.gate.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else}
    <form class="grid gap-5" onsubmit={submit} novalidate>
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}
      <Field label={m.name} placeholder={m.namePlaceholder} error={errors.name} autocomplete="organization" required bind:value={form.name} />
      <TypePicker label={m.type} bind:value={form.type} error={errors.type} />

      {#if zoneOpen}
        <Select label={m.timezone} hint={m.timezoneHint} error={errors.timezone} bind:value={form.timezone}>
          {#each ZONES as zone (zone)}
            <option value={zone}>{m.zones[zone]}</option>
          {/each}
        </Select>
      {:else}
        <p class="text-[13px] text-muted-foreground">
          {fill(m.timezoneIs, { zone: m.zones[form.timezone as keyof typeof m.zones] })} ·
          <button type="button" class="font-medium text-primary-strong hover:text-primary-hover" onclick={() => (zoneOpen = true)}>
            {m.timezoneChange}
          </button>
        </p>
      {/if}
      <p class="text-[13px] text-muted-foreground">{m.outletNote}</p>

      <div class="flex flex-wrap items-center gap-2">
        <Button type="submit" disabled={busy} class="flex-1 sm:flex-none">{busy ? m.submitting : m.submit}</Button>
        {#if !data.first}
          <Button variant="outline" href="/admin">{m.cancel}</Button>
        {/if}
      </div>
    </form>

    {#if data.first && session.userName}
      <p class="text-center text-[13px] text-muted-foreground">
        {fill(m.signedInAs, { name: session.userName })} ·
        <button type="button" class="text-primary-strong hover:text-primary-hover" onclick={signOut}>{m.signOut}</button>
      </p>
    {/if}
  {/if}
</main>
