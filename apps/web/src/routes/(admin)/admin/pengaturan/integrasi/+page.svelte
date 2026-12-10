<script lang="ts">
// Integrasi (docs/specs/public-api.md): API keys and webhooks, owner only (`integration.manage`).
// Creating a key or an endpoint and rotating a secret are sensitive: 403 `reauth_required` opens the password
// prompt and the same call runs once more. A secret is shown once, in a dialog, and is never kept in the page.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@pos/ui/ui/dialog";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@pos/ui/ui/tabs";
import KeyIcon from "phosphor-svelte/lib/Key";
import PlusIcon from "phosphor-svelte/lib/Plus";
import WebhooksLogoIcon from "phosphor-svelte/lib/WebhooksLogo";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { AuthApi } from "#lib/auth/api.js";
import { Reauth } from "#lib/auth/reauth.svelte.js";
import ReauthDialog from "#lib/auth/reauth-dialog.svelte";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import {
  type ApiKey,
  type Delivery,
  IntegrationsApi,
  type Options,
  type Webhook,
} from "#lib/integrations/api.js";
import { integrationsProblemText } from "#lib/integrations/errors.js";
import { canResend, labelList, lastResult, parseLimit, webhookState } from "#lib/integrations/summary.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.integrations;
const client = makeApiClient();
const api = new IntegrationsApi(client, () => session.businessId);
const reauth = new Reauth(new AuthApi(client));

const isOwner = $derived(session.business?.role === "owner");

let tab = $state("keys");
let options = $state<Options>({ scopes: [], event_types: [] });
let keys = $state<ApiKey[] | null>(null);
let hooks = $state<Webhook[] | null>(null);
let loadError = $state<string | null>(null);
let busy = $state(false);

async function load() {
  loadError = null;
  const [o, k, w] = await Promise.all([api.options(), api.keys(), api.webhooks()]);
  if (o.ok) options = o.data;
  if (k.ok) keys = k.data;
  if (w.ok) hooks = w.data;
  const failed = [o, k, w].find((r) => !r.ok);
  if (failed && !failed.ok) loadError = integrationsProblemText(failed.problem);
}

onMount(() => {
  if (isOwner && session.businessId !== null) void load();
});

/** Runs a sensitive call; on `reauth_required` asks for the password and runs it once more. */
async function sensitive<T>(
  run: () => Promise<{ ok: true; data: T } | { ok: false; problem: ApiProblem }>,
): Promise<{ ok: true; data: T } | { ok: false; problem: ApiProblem }> {
  let answer = await run();
  if (!answer.ok && answer.problem.code === "reauth_required" && (await reauth.ask())) answer = await run();
  return answer;
}

// A secret is shown once, in this dialog.
let secret = $state<{ title: string; text: string; copied: string; copy: string; done: string } | null>(null);
async function copySecret() {
  if (!secret) return;
  try {
    await navigator.clipboard.writeText(secret.text);
    toast.success(secret.copied);
  } catch {
    // The text stays selectable in the dialog.
  }
}

// New key
let keyOpen = $state(false);
let keyName = $state("");
let keyScopes = $state<string[]>([]);
let keyLimit = $state("");
let keyError = $state<string | null>(null);

function openKey() {
  keyName = "";
  keyScopes = [];
  keyLimit = "";
  keyError = null;
  keyOpen = true;
}

async function createKey() {
  const limit = parseLimit(keyLimit);
  if (keyName.trim() === "" || keyScopes.length === 0 || !limit.ok) {
    keyError = m.errors.validation;
    return;
  }
  busy = true;
  keyError = null;
  const made = await sensitive(() =>
    api.createKey({
      name: keyName.trim(),
      scopes: keyScopes as (
        | "catalog.read"
        | "orders.read"
        | "customers.read"
        | "stock.read"
        | "reports.read"
      )[],
      ...(limit.value !== undefined ? { rate_limit_per_min: limit.value } : {}),
    }),
  );
  busy = false;
  if (!made.ok) {
    keyError = integrationsProblemText(made.problem);
    return;
  }
  keyOpen = false;
  secret = { ...m.keys.created, text: made.data.secret };
  if (keys) keys = [made.data.key, ...keys];
}

// Revoke key
let revoking = $state<ApiKey | null>(null);
let revokeError = $state<string | null>(null);
async function revokeKey() {
  if (!revoking) return;
  busy = true;
  const done = await api.revokeKey(revoking.id);
  busy = false;
  if (!done.ok) {
    revokeError = integrationsProblemText(done.problem);
    return;
  }
  const updated = done.data;
  keys = (keys ?? []).map((k) => (k.id === updated.id ? updated : k));
  revoking = null;
  toast.success(m.keys.revokeDialog.done);
}

// New webhook
let hookOpen = $state(false);
let hookUrl = $state("");
let hookNote = $state("");
let hookEvents = $state<string[]>([]);
let hookError = $state<string | null>(null);

function openHook() {
  hookUrl = "";
  hookNote = "";
  hookEvents = [];
  hookError = null;
  hookOpen = true;
}

async function createHook() {
  if (hookUrl.trim() === "" || hookEvents.length === 0) {
    hookError = m.errors.validation;
    return;
  }
  busy = true;
  hookError = null;
  const made = await sensitive(() =>
    api.createWebhook({
      url: hookUrl.trim(),
      event_types: hookEvents,
      ...(hookNote.trim() ? { description: hookNote.trim() } : {}),
    }),
  );
  busy = false;
  if (!made.ok) {
    hookError = integrationsProblemText(made.problem);
    return;
  }
  hookOpen = false;
  secret = { ...m.webhooks.created, text: made.data.secret };
  if (hooks) hooks = [made.data.webhook, ...hooks];
}

function replaceHook(next: Webhook) {
  hooks = (hooks ?? []).map((h) => (h.id === next.id ? next : h));
}

async function toggle(hook: Webhook) {
  busy = true;
  const done = await api.setWebhookStatus(hook.id, hook.status === "active" ? "disabled" : "active");
  busy = false;
  if (!done.ok) return void toast.error(integrationsProblemText(done.problem));
  replaceHook(done.data);
  toast.success(m.webhooks.toggled);
}

async function sendTest(hook: Webhook) {
  busy = true;
  const done = await api.test(hook.id);
  busy = false;
  if (!done.ok) return void toast.error(integrationsProblemText(done.problem));
  if (done.data.status === "delivered") toast.success(m.webhooks.tested);
  else toast.error(fill(m.webhooks.testFailed, { reason: lastResult(done.data) }));
  if (logHook?.id === hook.id) void loadLog(true);
}

// Rotate secret
let rotating = $state<Webhook | null>(null);
let rotateError = $state<string | null>(null);
async function rotate() {
  if (!rotating) return;
  const hook = rotating;
  busy = true;
  rotateError = null;
  const done = await sensitive(() => api.rotateSecret(hook.id));
  busy = false;
  if (!done.ok) {
    rotateError = integrationsProblemText(done.problem);
    return;
  }
  rotating = null;
  replaceHook(done.data.webhook);
  secret = { ...m.webhooks.created, title: m.webhooks.created.rotated, text: done.data.secret };
}

// Delivery log
let logHook = $state<Webhook | null>(null);
let logItems = $state<Delivery[]>([]);
let logNext = $state<string | null>(null);
let logError = $state<string | null>(null);
let logLoading = $state(false);

async function loadLog(fresh: boolean) {
  if (!logHook) return;
  logLoading = true;
  logError = null;
  const page = await api.deliveries(logHook.id, fresh ? undefined : (logNext ?? undefined));
  logLoading = false;
  if (!page.ok) {
    logError = integrationsProblemText(page.problem);
    return;
  }
  logItems = fresh ? page.data.items : [...logItems, ...page.data.items];
  logNext = page.data.next_cursor;
}

function openLog(hook: Webhook) {
  logHook = hook;
  logItems = [];
  logNext = null;
  void loadLog(true);
}

async function resend(d: Delivery) {
  const done = await api.resend(d.id);
  if (!done.ok) return void toast.error(integrationsProblemText(done.problem));
  logItems = logItems.map((x) => (x.id === done.data.id ? done.data : x));
  toast.success(m.webhooks.resent);
}

function when(iso: string | null): string {
  return iso ? new Date(iso).toLocaleString("id-ID", { dateStyle: "medium", timeStyle: "short" }) : m.never;
}

function toggleIn(list: string[], key: string, on: boolean): string[] {
  return on ? [...list, key] : list.filter((k) => k !== key);
}
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />

  {#if !isOwner}
    <Alert role="alert"><AlertDescription>{m.ownerOnly}</AlertDescription></Alert>
  {:else}
    {#if loadError}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex items-center justify-between gap-3">
          {loadError}
          <Button size="sm" variant="outline" onclick={load}>{m.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}
    <p class="text-xs text-muted-foreground">{m.docs}</p>

    {#if keys === null && hooks === null && !loadError}
      <div class="grid gap-2" role="status" aria-label={m.loading}>
        {#each [0, 1, 2] as n (n)}<Skeleton class="h-12 w-full" />{/each}
      </div>
    {:else}
      <Tabs bind:value={tab}>
        <TabsList variant="line" class="min-w-max">
          <TabsTrigger value="keys" class="data-[state=active]:border-primary" data-testid="tab-keys">{m.tabs.keys}</TabsTrigger>
          <TabsTrigger value="webhooks" class="data-[state=active]:border-primary" data-testid="tab-webhooks">{m.tabs.webhooks}</TabsTrigger>
        </TabsList>

        <TabsContent value="keys" class="grid gap-[14px] pt-2">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <p class="max-w-2xl text-sm text-foreground-2">{m.keys.lead}</p>
            <Button onclick={openKey} data-testid="new-key"><PlusIcon aria-hidden="true" />{m.keys.new}</Button>
          </div>
          {#if keys !== null && keys.length === 0}
            <EmptyState icon={KeyIcon} title={m.keys.emptyTitle} description={m.keys.empty} />
          {:else if keys}
            <div class="overflow-x-auto rounded-xl border border-border bg-card">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{m.keys.table.name}</TableHead>
                    <TableHead>{m.keys.table.prefix}</TableHead>
                    <TableHead>{m.keys.table.scopes}</TableHead>
                    <TableHead>{m.keys.table.lastUsed}</TableHead>
                    <TableHead>{m.keys.table.limit}</TableHead>
                    <TableHead>{m.keys.table.status}</TableHead>
                    <TableHead class="text-end">{m.keys.table.actions}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {#each keys as key (key.id)}
                    <TableRow data-testid="key-row" class={key.revoked_at ? "opacity-60" : ""}>
                      <TableCell class="font-medium">{key.name}</TableCell>
                      <TableCell class="font-mono text-sm">{key.prefix}…</TableCell>
                      <TableCell class="max-w-64 text-sm">{labelList(options.scopes, key.scopes)}</TableCell>
                      <TableCell>{when(key.last_used_at)}</TableCell>
                      <TableCell>{key.rate_limit_per_min}</TableCell>
                      <TableCell><Badge variant={key.revoked_at ? "secondary" : "success"}>{key.revoked_at ? m.keys.revoked : m.keys.active}</Badge></TableCell>
                      <TableCell class="text-end">
                        {#if !key.revoked_at}
                          <Button size="sm" variant="ghost" onclick={() => { revoking = key; revokeError = null; }} aria-label={`${m.keys.revoke} ${key.name}`}>{m.keys.revoke}</Button>
                        {/if}
                      </TableCell>
                    </TableRow>
                  {/each}
                </TableBody>
              </Table>
            </div>
          {/if}
        </TabsContent>

        <TabsContent value="webhooks" class="grid gap-[14px] pt-2">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <p class="max-w-2xl text-sm text-foreground-2">{m.webhooks.lead}</p>
            <Button onclick={openHook} data-testid="new-webhook"><PlusIcon aria-hidden="true" />{m.webhooks.new}</Button>
          </div>
          {#if hooks !== null && hooks.length === 0}
            <EmptyState icon={WebhooksLogoIcon} title={m.webhooks.emptyTitle} description={m.webhooks.empty} />
          {:else if hooks}
            <div class="overflow-x-auto rounded-xl border border-border bg-card">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{m.webhooks.table.url}</TableHead>
                    <TableHead>{m.webhooks.table.events}</TableHead>
                    <TableHead>{m.webhooks.table.status}</TableHead>
                    <TableHead class="text-end">{m.webhooks.table.actions}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {#each hooks as hook (hook.id)}
                    {@const state = webhookState(hook)}
                    <TableRow data-testid="webhook-row">
                      <TableCell class="max-w-72">
                        <p class="break-all font-mono text-sm">{hook.url}</p>
                        {#if hook.description}<p class="mt-1 text-xs text-muted-foreground">{hook.description}</p>{/if}
                        <p class="mt-1 text-xs text-muted-foreground">{fill(m.webhooks.secretEnding, { hint: hook.secret_hint })}</p>
                      </TableCell>
                      <TableCell class="max-w-56 text-sm">{labelList(options.event_types, hook.event_types)}</TableCell>
                      <TableCell>
                        <Badge variant={state.variant}>{state.label}</Badge>
                        {#if hook.consecutive_failures > 0}
                          <p class="mt-1 text-xs text-muted-foreground">{m.webhooks.table.failures}: {hook.consecutive_failures}</p>
                        {/if}
                      </TableCell>
                      <TableCell class="text-end">
                        <div class="flex flex-wrap justify-end gap-1">
                          <Button size="sm" variant="ghost" disabled={busy} onclick={() => openLog(hook)}>{m.webhooks.log}</Button>
                          <Button size="sm" variant="ghost" disabled={busy} onclick={() => sendTest(hook)}>{m.webhooks.test}</Button>
                          <Button size="sm" variant="ghost" disabled={busy} onclick={() => toggle(hook)}>{hook.status === "active" ? m.webhooks.disable : m.webhooks.enable}</Button>
                          <Button size="sm" variant="ghost" disabled={busy} onclick={() => { rotating = hook; rotateError = null; }}>{m.webhooks.rotate}</Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  {/each}
                </TableBody>
              </Table>
            </div>
          {/if}
        </TabsContent>
      </Tabs>
    {/if}
  {/if}
</main>

<Dialog bind:open={keyOpen}>
  <DialogContent>
    <DialogHeader><DialogTitle>{m.keys.form.title}</DialogTitle></DialogHeader>
    {#if keyError}<Alert variant="destructive" role="alert"><AlertDescription>{keyError}</AlertDescription></Alert>{/if}
    <label class="grid gap-1 text-sm">
      {m.keys.form.name}
      <Input bind:value={keyName} maxlength={80} placeholder={m.keys.form.namePlaceholder} data-testid="key-name" />
    </label>
    <fieldset class="grid gap-2 text-sm">
      <legend class="mb-1">{m.keys.form.scopes}</legend>
      {#each options.scopes as scope (scope.key)}
        <label class="flex items-center gap-2">
          <input type="checkbox" checked={keyScopes.includes(scope.key)} onchange={(e) => (keyScopes = toggleIn(keyScopes, scope.key, e.currentTarget.checked))} />
          {scope.label}
        </label>
      {/each}
    </fieldset>
    <label class="grid gap-1 text-sm">
      {m.keys.form.limit}
      <Input bind:value={keyLimit} inputmode="numeric" placeholder="120" />
      <span class="text-xs text-muted-foreground">{m.keys.form.limitHelp}</span>
    </label>
    <DialogFooter>
      <Button variant="outline" onclick={() => (keyOpen = false)}>{m.keys.form.cancel}</Button>
      <Button disabled={busy} onclick={createKey} data-testid="create-key">{busy ? m.keys.form.creating : m.keys.form.create}</Button>
    </DialogFooter>
  </DialogContent>
</Dialog>

<Dialog open={revoking !== null} onOpenChange={(open) => { if (!open) revoking = null; }}>
  <DialogContent>
    <DialogHeader>
      <DialogTitle>{fill(m.keys.revokeDialog.title, { name: revoking?.name ?? "" })}</DialogTitle>
      <DialogDescription>{m.keys.revokeDialog.body}</DialogDescription>
    </DialogHeader>
    {#if revokeError}<Alert variant="destructive" role="alert"><AlertDescription>{revokeError}</AlertDescription></Alert>{/if}
    <DialogFooter>
      <Button variant="outline" onclick={() => (revoking = null)}>{m.keys.revokeDialog.cancel}</Button>
      <Button variant="destructive" disabled={busy} onclick={revokeKey}>{m.keys.revokeDialog.confirm}</Button>
    </DialogFooter>
  </DialogContent>
</Dialog>

<Dialog bind:open={hookOpen}>
  <DialogContent>
    <DialogHeader><DialogTitle>{m.webhooks.form.title}</DialogTitle></DialogHeader>
    {#if hookError}<Alert variant="destructive" role="alert"><AlertDescription>{hookError}</AlertDescription></Alert>{/if}
    <label class="grid gap-1 text-sm">
      {m.webhooks.form.url}
      <Input bind:value={hookUrl} type="url" placeholder={m.webhooks.form.urlPlaceholder} data-testid="hook-url" />
    </label>
    <label class="grid gap-1 text-sm">
      {m.webhooks.form.description}
      <Input bind:value={hookNote} maxlength={200} />
    </label>
    <fieldset class="grid gap-2 text-sm">
      <legend class="mb-1">{m.webhooks.form.events}</legend>
      {#each options.event_types as ev (ev.key)}
        <label class="flex items-center gap-2">
          <input type="checkbox" checked={hookEvents.includes(ev.key)} onchange={(e) => (hookEvents = toggleIn(hookEvents, ev.key, e.currentTarget.checked))} />
          {ev.label}
        </label>
      {/each}
    </fieldset>
    <DialogFooter>
      <Button variant="outline" onclick={() => (hookOpen = false)}>{m.webhooks.form.cancel}</Button>
      <Button disabled={busy} onclick={createHook} data-testid="create-webhook">{busy ? m.webhooks.form.creating : m.webhooks.form.create}</Button>
    </DialogFooter>
  </DialogContent>
</Dialog>

<Dialog open={rotating !== null} onOpenChange={(open) => { if (!open) rotating = null; }}>
  <DialogContent>
    <DialogHeader>
      <DialogTitle>{m.webhooks.rotateDialog.title}</DialogTitle>
      <DialogDescription>{m.webhooks.rotateDialog.body}</DialogDescription>
    </DialogHeader>
    {#if rotateError}<Alert variant="destructive" role="alert"><AlertDescription>{rotateError}</AlertDescription></Alert>{/if}
    <DialogFooter>
      <Button variant="outline" onclick={() => (rotating = null)}>{m.webhooks.rotateDialog.cancel}</Button>
      <Button variant="destructive" disabled={busy} onclick={rotate}>{m.webhooks.rotateDialog.confirm}</Button>
    </DialogFooter>
  </DialogContent>
</Dialog>

<Dialog open={secret !== null} onOpenChange={(open) => { if (!open) secret = null; }}>
  <DialogContent>
    <DialogHeader>
      <DialogTitle>{secret?.title}</DialogTitle>
      <DialogDescription>{tab === "keys" ? m.keys.created.body : m.webhooks.created.body}</DialogDescription>
    </DialogHeader>
    <p class="break-all rounded-lg border border-border bg-card p-3 font-mono text-sm select-all" data-testid="secret-text">{secret?.text}</p>
    <DialogFooter>
      <Button variant="outline" onclick={copySecret}>{secret?.copy}</Button>
      <Button onclick={() => (secret = null)} data-testid="secret-done">{secret?.done}</Button>
    </DialogFooter>
  </DialogContent>
</Dialog>

<Dialog open={logHook !== null} onOpenChange={(open) => { if (!open) logHook = null; }}>
  <DialogContent class="max-w-3xl">
    <DialogHeader>
      <DialogTitle>{m.webhooks.logDialog.title}</DialogTitle>
      <DialogDescription class="break-all font-mono text-xs">{logHook?.url}</DialogDescription>
    </DialogHeader>
    {#if logError}<Alert variant="destructive" role="alert"><AlertDescription>{logError}</AlertDescription></Alert>{/if}
    {#if logItems.length === 0 && !logLoading && !logError}
      <p class="text-sm text-muted-foreground">{m.webhooks.logDialog.empty}</p>
    {:else}
      <div class="max-h-[50vh] overflow-auto rounded-xl border border-border bg-card">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{m.webhooks.logDialog.time}</TableHead>
              <TableHead>{m.webhooks.logDialog.event}</TableHead>
              <TableHead>{m.webhooks.logDialog.status}</TableHead>
              <TableHead>{m.webhooks.logDialog.attempts}</TableHead>
              <TableHead>{m.webhooks.logDialog.result}</TableHead>
              <TableHead class="text-end"></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {#each logItems as d (d.id)}
              <TableRow data-testid="delivery-row">
                <TableCell class="whitespace-nowrap text-sm">{when(d.created_at)}</TableCell>
                <TableCell class="font-mono text-xs">{d.event_type}</TableCell>
                <TableCell>
                  <Badge variant={d.status === "delivered" ? "success" : d.status === "dead" ? "destructive" : "warning"}>{m.webhooks.delivery[d.status]}</Badge>
                  {#if d.status === "failed"}<p class="mt-1 text-xs text-muted-foreground">{m.webhooks.logDialog.next}: {when(d.next_attempt_at)}</p>{/if}
                </TableCell>
                <TableCell>{d.attempts}</TableCell>
                <TableCell class="text-sm">{lastResult(d)}</TableCell>
                <TableCell class="text-end">
                  {#if canResend(d)}<Button size="sm" variant="ghost" onclick={() => resend(d)}>{m.webhooks.logDialog.resend}</Button>{/if}
                </TableCell>
              </TableRow>
            {/each}
          </TableBody>
        </Table>
      </div>
    {/if}
    <DialogFooter>
      {#if logNext}<Button variant="outline" disabled={logLoading} onclick={() => loadLog(false)}>{m.webhooks.logDialog.more}</Button>{/if}
      <Button onclick={() => (logHook = null)}>{m.webhooks.logDialog.close}</Button>
    </DialogFooter>
  </DialogContent>
</Dialog>

<ReauthDialog {reauth} lead={m.reauthLead} />
