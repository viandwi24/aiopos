<script lang="ts">
// "Piti milik sendiri" (module payments.piti_own, CORE-38): the owner pastes the API key and webhook secret of their own
// Piti account. They are password fields, go out in one body and are never shown again: the page keeps only the last
// four characters and the mode the server gives back. Saving and removing ask for the password again (403 `reauth_required`).
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { AuthApi } from "../auth/api.js";
import { Reauth } from "../auth/reauth.svelte.js";
import ReauthDialog from "../auth/reauth-dialog.svelte";
import type { ApiProblem } from "../catalog/errors.js";
import { fill } from "../catalog/text.js";
import { businessStore } from "../shell/instance.js";
import { dateTimeIn } from "../time.js";
import ConfirmDialog from "../ui/confirm-dialog.svelte";
import Panel from "../ui/panel.svelte";
import { type OwnAccount, PitiApi } from "./api.js";
import { pitiProblemText } from "./errors.js";
import { keysError } from "./rules.js";

const m = messages.piti.own;
const client = makeApiClient();
const api = new PitiApi(client, () => session.businessId);
const reauth = new Reauth(new AuthApi(client));

let own = $state<OwnAccount | null>(null);
let moduleOff = $state(false);
let unavailable = $state(false);
let loadError = $state<string | null>(null);
let loadedFor = $state<string | null>(null);

let apiKey = $state("");
let secret = $state("");
let formError = $state<string | null>(null);
let saving = $state(false);
let preparing = $state(false);
let testing = $state(false);
let removeOpen = $state(false);
let removing = $state(false);
let removeError = $state<string | null>(null);

type Answer<T> = { ok: true; data: T } | { ok: false; problem: ApiProblem };

/** Runs a sensitive call; on `reauth_required` asks for the password and runs it once more. */
async function sensitive<T>(run: () => Promise<Answer<T>>): Promise<Answer<T>> {
  let r = await run();
  if (!r.ok && r.problem.code === "reauth_required" && (await reauth.ask())) r = await run();
  return r;
}

function problem(p: ApiProblem): string | null {
  if (p.code === "module_not_active") {
    moduleOff = true;
    return null;
  }
  if (p.code === "piti_not_available") {
    unavailable = true;
    return null;
  }
  return pitiProblemText(p);
}

async function load() {
  loadError = null;
  const r = await api.own();
  if (!r.ok) {
    loadError = problem(r.problem);
    return;
  }
  own = r.data;
  if (!r.data.enabled) unavailable = true;
}

$effect(() => {
  const id = session.businessId;
  if (!id || loadedFor === id) return;
  loadedFor = id;
  own = null;
  moduleOff = false;
  unavailable = false;
  void load();
});

async function prepare() {
  if (preparing) return;
  preparing = true;
  const r = await api.prepareOwn();
  preparing = false;
  if (!r.ok) {
    loadError = problem(r.problem);
    return;
  }
  own = r.data;
}

async function copyUrl() {
  if (!own?.webhook_url) return;
  try {
    await navigator.clipboard.writeText(own.webhook_url);
    toast.success(m.webhook.copied);
  } catch {
    // The address stays selectable on the page.
  }
}

async function save(event: SubmitEvent) {
  event.preventDefault();
  if (saving) return;
  formError = keysError(apiKey, secret);
  if (formError !== null) return;
  saving = true;
  const r = await sensitive(() => api.saveKeys(apiKey.trim(), secret.trim()));
  saving = false;
  if (!r.ok) {
    if (r.problem.code !== "reauth_required") formError = problem(r.problem);
    return;
  }
  // The typed values leave the page as soon as the server has them.
  apiKey = "";
  secret = "";
  own = r.data;
  toast.success(m.keys.saved);
}

async function test() {
  if (testing) return;
  testing = true;
  loadError = null;
  const r = await api.testOwn();
  testing = false;
  if (!r.ok) {
    loadError = problem(r.problem);
    return;
  }
  own = r.data;
}

async function remove() {
  if (removing) return;
  removing = true;
  removeError = null;
  const r = await sensitive(() => api.removeOwn());
  removing = false;
  if (!r.ok) {
    if (r.problem.code !== "reauth_required") removeError = problem(r.problem);
    return;
  }
  removeOpen = false;
  own = r.data;
  toast.success(m.remove.removed);
}

const tz = $derived(businessStore.timezone);
const conn = $derived(own?.connection ?? null);
</script>

{#if moduleOff}
  <Alert data-testid="own-module-off">
    <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
      {m.moduleOff}
      <Button size="sm" variant="outline" href="/admin/modul">{m.toModules}</Button>
    </AlertDescription>
  </Alert>
{:else if unavailable}
  <Alert data-testid="own-unavailable"><AlertDescription>{m.unavailable}</AlertDescription></Alert>
{:else if loadError && !own}
  <Alert variant="destructive" role="alert">
    <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
      {loadError}<Button size="sm" variant="outline" onclick={() => void load()}>{messages.common.retry}</Button>
    </AlertDescription>
  </Alert>
{:else if own}
  <Panel title={m.state.title} testid="own-state">
    {#if own.key_configured}
      <div class="flex flex-wrap items-center gap-2 text-[13px]">
        <span class="num" data-testid="own-last4">{fill(m.state.last4, { last4: own.api_key_last4 ?? "" })}</span>
        {#if own.mode}<Badge variant="outline">{messages.piti.mode[own.mode]}</Badge>{/if}
        {#if own.status}<Badge variant={own.status === "active" ? "success" : own.status === "suspended" ? "destructive" : "warning"} data-testid="own-status">{m.accountStatus[own.status] ?? own.status}</Badge>{/if}
        <span class="text-muted-foreground">{own.secret_set ? m.state.secretSet : m.state.secretMissing}</span>
      </div>
    {:else}
      <p class="text-[13px] text-muted-foreground" data-testid="own-none">{m.state.none}</p>
    {/if}
    {#if own.key_configured}
      <div class="flex flex-wrap items-center gap-2">
        <Button size="sm" variant="outline" disabled={testing} onclick={() => void test()} data-testid="own-test">{testing ? m.test.testing : m.test.action}</Button>
        <Button size="sm" variant="outline" onclick={() => (removeOpen = true)} data-testid="own-remove">{m.remove.action}</Button>
      </div>
    {/if}
    {#if conn}
      <div class="grid gap-0.5 rounded-lg border border-border bg-muted p-3 text-[13px]" data-testid="own-connection" role="status">
        <p class="font-medium">{conn.ok ? m.test.ok : fill(m.test.fail, { message: conn.message })}</p>
        {#if conn.ok}
          <p>{!conn.webhook_url_set ? m.test.webhookMissing : conn.webhook_matches ? m.test.webhookOk : m.test.webhookMismatch}</p>
        {/if}
        <ul class="mt-1 grid gap-0.5" data-testid="own-checklist" aria-label={m.test.checklist}>
          <li data-testid="check-key" data-ok={conn.ok}>{conn.ok ? m.test.keyOk : m.test.keyBad}</li>
          <li data-testid="check-url" data-ok={conn.webhook_url_set && conn.webhook_matches}>{conn.webhook_url_set && conn.webhook_matches ? m.test.urlOk : m.test.urlBad}</li>
          <li data-testid="check-secret" data-ok={conn.secret_verified === true}>{conn.secret_verified === true ? m.test.secretOk : m.test.secretBad}</li>
        </ul>
        {#if own.status !== "active" && conn.ok && conn.message}
          <p class="mt-1" data-testid="own-reason"><span class="font-medium">{m.test.reason}:</span> {conn.message}</p>
        {/if}
        <p class="text-xs text-muted-foreground">{fill(m.test.at, { when: dateTimeIn(conn.tested_at, tz) })}</p>
      </div>
    {/if}
    {#if loadError}<Alert variant="destructive" role="alert"><AlertDescription>{loadError}</AlertDescription></Alert>{/if}
  </Panel>

  <Panel title={m.webhook.title} description={m.webhook.lead} testid="own-webhook">
    {#if own.webhook_url}
      <div class="flex flex-wrap items-center gap-2">
        <code class="num min-w-0 flex-1 break-all rounded-md border border-border bg-muted px-2.5 py-1.5 text-[13px]" data-testid="own-webhook-url">{own.webhook_url}</code>
        <Button size="sm" variant="outline" onclick={() => void copyUrl()} data-testid="own-copy">{m.webhook.copy}</Button>
      </div>
    {:else}
      <div><Button variant="outline" disabled={preparing} onclick={() => void prepare()} data-testid="own-prepare">{preparing ? m.webhook.preparing : m.webhook.prepare}</Button></div>
    {/if}
  </Panel>

  <Panel title={m.keys.title} description={m.keys.saveInfo} testid="own-keys">
    <form class="grid gap-3 sm:max-w-xl" onsubmit={save} autocomplete="off">
      <label class="grid gap-1.5 text-[13px] font-medium">
        {m.keys.apiKey}
        <Input type="password" bind:value={apiKey} autocomplete="off" spellcheck={false} data-testid="own-api-key" />
        <span class="text-xs font-normal text-muted-foreground">{m.keys.apiKeyHint}</span>
      </label>
      <label class="grid gap-1.5 text-[13px] font-medium">
        {m.keys.secret}
        <Input type="password" bind:value={secret} autocomplete="off" spellcheck={false} data-testid="own-secret" />
        <span class="text-xs font-normal text-muted-foreground">{m.keys.secretHint}</span>
      </label>
      {#if formError}<Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>{/if}
      <div><Button type="submit" disabled={saving} data-testid="own-save">{saving ? m.keys.saving : m.keys.save}</Button></div>
    </form>
  </Panel>
{/if}

<ConfirmDialog
  bind:open={removeOpen}
  title={m.remove.title}
  description={m.remove.description}
  confirmLabel={m.remove.confirm}
  destructive
  busy={removing}
  error={removeError}
  onconfirm={() => void remove()}
/>
<ReauthDialog {reauth} lead={m.keys.reauthLead} />
