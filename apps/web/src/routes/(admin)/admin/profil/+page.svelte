<script lang="ts">
// Profil saya (PAR-19): the signed-in account itself, not a business. Name, phone and email (a new contact is proven with
// a code sent to it), password change, and "keluar dari semua perangkat". A new contact and a password entry are
// sensitive: 403 `reauth_required` opens the password prompt once and the same step is repeated.
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { onMount } from "svelte";
import { messages } from "#lib";
import { AccountApi, type AccountProfile, accountProblemText, type ContactKind } from "#lib/account/api.js";
import { makeApiClient } from "#lib/api/client.js";
import type { Result } from "#lib/api/result.js";
import { session } from "#lib/api/session.svelte.js";
import { AuthApi } from "#lib/auth/api.js";
import { Reauth } from "#lib/auth/reauth.svelte.js";
import ReauthDialog from "#lib/auth/reauth-dialog.svelte";
import { fill } from "#lib/catalog/text.js";
import PageHeader from "#lib/ui/page-header.svelte";
import Panel from "#lib/ui/panel.svelte";

const m = messages.account;
const client = makeApiClient();
const api = new AccountApi(client);
const reauth = new Reauth(new AuthApi(client));

let profile = $state<AccountProfile | null>(null);
let loadError = $state<string | null>(null);

let name = $state("");
let nameBusy = $state(false);
let nameError = $state<string | null>(null);

// A new contact: step "ask" (typing it), step "code" (waiting for the code), or null (not changing).
let changing = $state<{ kind: ContactKind; step: "ask" | "code"; hint?: string } | null>(null);
let contactValue = $state("");
let contactCode = $state("");
let contactBusy = $state(false);
let contactError = $state<string | null>(null);

let current = $state("");
let next = $state("");
let again = $state("");
let pwBusy = $state(false);
let pwErrors = $state<{ current?: string; next?: string; again?: string }>({});
let pwError = $state<string | null>(null);

let revokeBusy = $state(false);

onMount(load);

async function load() {
  const r = await api.profile();
  if (!r.ok) {
    loadError = accountProblemText(r.problem);
    return;
  }
  profile = r.data;
  name = r.data.full_name;
}

async function saveName(event: SubmitEvent) {
  event.preventDefault();
  if (nameBusy || !profile) return;
  nameBusy = true;
  nameError = null;
  const r = await api.updateName(name.trim());
  nameBusy = false;
  if (!r.ok) {
    nameError = accountProblemText(r.problem);
    return;
  }
  profile = r.data;
  name = r.data.full_name;
  session.userName = r.data.full_name;
  toast.success(m.profile.nameSaved);
}

function startChange(kind: ContactKind) {
  changing = { kind, step: "ask" };
  contactValue = "";
  contactCode = "";
  contactError = null;
}

/** Runs a step that may ask for the password: on 403 `reauth_required` the prompt opens and the step runs once more. */
async function withReauth<T>(step: () => Promise<Result<T>>): Promise<Result<T>> {
  let answer = await step();
  if (!answer.ok && answer.problem.code === "reauth_required" && (await reauth.ask())) answer = await step();
  return answer;
}

async function sendCode(event: SubmitEvent) {
  event.preventDefault();
  if (!changing || contactBusy) return;
  contactBusy = true;
  contactError = null;
  const kind = changing.kind;
  const r = await withReauth(() => api.requestContact(kind, contactValue.trim()));
  contactBusy = false;
  if (!r.ok) {
    contactError = accountProblemText(r.problem);
    return;
  }
  changing = { kind, step: "code", hint: r.data.contact_hint ?? undefined };
}

async function verify(event: SubmitEvent) {
  event.preventDefault();
  if (!changing || contactBusy) return;
  contactBusy = true;
  contactError = null;
  const kind = changing.kind;
  const r = await withReauth(() => api.verifyContact(kind, contactValue.trim(), contactCode.trim()));
  contactBusy = false;
  if (!r.ok) {
    contactError = accountProblemText(r.problem);
    return;
  }
  profile = r.data;
  changing = null;
  toast.success(m.profile.changed);
}

async function changePassword(event: SubmitEvent) {
  event.preventDefault();
  if (pwBusy) return;
  pwError = null;
  pwErrors = {
    ...(current === "" ? { current: m.errors.validation } : {}),
    ...(next.length < 8 ? { next: m.password.nextHint } : {}),
    ...(again !== next ? { again: m.password.mismatch } : {}),
  };
  if (Object.keys(pwErrors).length > 0) return;
  pwBusy = true;
  const r = await api.changePassword(current, next);
  pwBusy = false;
  if (!r.ok) {
    const field = r.problem.fields?.[0];
    if (field?.field === "current_password") pwErrors = { current: field.message };
    else if (field?.field === "new_password") pwErrors = { next: field.message };
    else pwError = accountProblemText(r.problem);
    return;
  }
  current = next = again = "";
  toast.success(r.data.revoked > 0 ? fill(m.password.done, { n: r.data.revoked }) : m.password.doneNone);
}

async function revokeOthers() {
  if (revokeBusy) return;
  revokeBusy = true;
  const r = await api.revokeOthers();
  revokeBusy = false;
  if (!r.ok) {
    toast.error(accountProblemText(r.problem));
    return;
  }
  toast.success(r.data.revoked > 0 ? fill(m.sessions.done, { n: r.data.revoked }) : m.sessions.doneNone);
}
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]" data-testid="profile-page">
  <PageHeader title={m.title} lead={m.lead} />

  {#if loadError}
    <Alert variant="destructive" role="alert"><AlertDescription>{loadError}</AlertDescription></Alert>
  {:else if !profile}
    <Skeleton class="h-40 w-full" />
  {:else}
    <Panel title={m.profile.title}>
      <form class="grid gap-3" onsubmit={saveName} novalidate>
        <Field label={m.profile.name} error={nameError ?? undefined} autocomplete="name" bind:value={name} />
        <div><Button type="submit" disabled={nameBusy || name.trim() === profile.full_name} data-testid="save-name">{m.profile.saveName}</Button></div>
      </form>
      <dl class="grid gap-3 border-t border-border-2 pt-3">
        {#each [{ kind: "phone", label: m.profile.phone, value: profile.phone, ok: profile.phone_verified }, { kind: "email", label: m.profile.email, value: profile.email, ok: profile.email_verified }] as row (row.kind)}
          <div class="grid gap-2" data-testid={`contact-${row.kind}`}>
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="grid gap-0.5">
                <dt class="text-[13px] text-muted-foreground">{row.label}</dt>
                <dd class="flex items-center gap-2 text-[14px] font-medium">
                  {row.value ?? m.profile.none}
                  {#if row.value && row.ok}<Badge variant="secondary">{m.profile.verified}</Badge>{/if}
                </dd>
              </div>
              {#if changing?.kind !== row.kind}
                <Button variant="outline" size="sm" onclick={() => startChange(row.kind as ContactKind)} data-testid={`change-${row.kind}`}>
                  {row.value ? m.profile.change : m.profile.add}
                </Button>
              {/if}
            </div>
            {#if changing?.kind === row.kind}
              {#if changing.step === "ask"}
                <form class="grid gap-2" onsubmit={sendCode} novalidate>
                  <Field
                    label={row.kind === "phone" ? m.profile.newPhone : m.profile.newEmail}
                    hint={m.profile.changeHint}
                    type={row.kind === "phone" ? "tel" : "email"}
                    bind:value={contactValue}
                  />
                  {#if contactError}<p class="text-[13px] text-destructive-text" role="alert">{contactError}</p>{/if}
                  <div class="flex gap-2">
                    <Button type="submit" size="sm" disabled={contactBusy || contactValue.trim() === ""} data-testid="send-code">{contactBusy ? m.profile.sending : m.profile.sendCode}</Button>
                    <Button type="button" variant="outline" size="sm" onclick={() => (changing = null)}>{m.profile.cancel}</Button>
                  </div>
                </form>
              {:else}
                <form class="grid gap-2" onsubmit={verify} novalidate>
                  <p class="text-[13px] text-muted-foreground">{fill(m.profile.codeSentTo, { hint: changing.hint ?? contactValue })}</p>
                  <Field label={m.profile.code} inputmode="numeric" maxlength={6} class="[&_input]:font-mono" bind:value={contactCode} />
                  {#if contactError}<p class="text-[13px] text-destructive-text" role="alert">{contactError}</p>{/if}
                  <div class="flex gap-2">
                    <Button type="submit" size="sm" disabled={contactBusy || contactCode.trim().length !== 6} data-testid="verify-code">{contactBusy ? m.profile.verifying : m.profile.verify}</Button>
                    <Button type="button" variant="outline" size="sm" onclick={() => (changing = null)}>{m.profile.cancel}</Button>
                  </div>
                </form>
              {/if}
            {/if}
          </div>
        {/each}
      </dl>
    </Panel>

    <Panel title={m.password.title} description={m.password.lead}>
      <form class="grid gap-3" onsubmit={changePassword} novalidate data-testid="password-form">
        {#if pwError}<Alert variant="destructive" role="alert"><AlertDescription>{pwError}</AlertDescription></Alert>{/if}
        <Field label={m.password.current} type="password" autocomplete="current-password" error={pwErrors.current} bind:value={current} />
        <Field label={m.password.next} hint={m.password.nextHint} type="password" autocomplete="new-password" error={pwErrors.next} bind:value={next} />
        <Field label={m.password.confirm} type="password" autocomplete="new-password" error={pwErrors.again} bind:value={again} />
        <div><Button type="submit" disabled={pwBusy} data-testid="change-password">{pwBusy ? m.password.submitting : m.password.submit}</Button></div>
      </form>
    </Panel>

    <Panel title={m.sessions.title} description={m.sessions.lead}>
      <div><Button variant="outline" onclick={revokeOthers} disabled={revokeBusy} data-testid="revoke-others">{revokeBusy ? m.sessions.revoking : m.sessions.revoke}</Button></div>
    </Panel>
  {/if}
</main>

<ReauthDialog {reauth} lead={m.reauthLead} />
