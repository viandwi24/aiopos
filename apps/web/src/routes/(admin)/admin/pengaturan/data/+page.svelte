<script lang="ts">
// Data & akses (A-17, owner only): full data export (CORE-36) and temporary support access (US-152). Both requests
// are sensitive: 403 `reauth_required` opens the password prompt and the same call, with the same id, runs once
// more. The export is built on the server in the background; this page asks for its state until it is ready and
// then says so (the owner may leave: the list shows it on the next visit).
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import ArchiveIcon from "phosphor-svelte/lib/Archive";
import DownloadSimpleIcon from "phosphor-svelte/lib/DownloadSimple";
import LifebuoyIcon from "phosphor-svelte/lib/Lifebuoy";
import { onDestroy, onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { AuthApi } from "#lib/auth/api.js";
import { Reauth } from "#lib/auth/reauth.svelte.js";
import ReauthDialog from "#lib/auth/reauth-dialog.svelte";
import { fill } from "#lib/catalog/text.js";
import { DataApi, type DataExport, type SupportGrant } from "#lib/data/api.js";
import {
  activeGrant,
  exportProblemText,
  exportState,
  exportStateText,
  exportTone,
  GRANT_HOURS,
  supportProblemText,
  totalRows,
  zipName,
} from "#lib/data/export.js";
import { FilesApi } from "#lib/files/api.js";
import StoragePanel from "#lib/files/storage-panel.svelte";
import { uuidv7 } from "#lib/ids.js";
import { businessStore } from "#lib/shell/instance.js";
import { dateTimeIn } from "#lib/time.js";
import ConfirmDialog from "#lib/ui/confirm-dialog.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import Panel from "#lib/ui/panel.svelte";

const m = messages.data;
const client = makeApiClient();
const api = new DataApi(client, () => session.businessId);
const filesApi = new FilesApi(client, () => session.businessId);
const reauth = new Reauth(new AuthApi(client));
let reauthLead = $state<string>(m.export.reauthLead);

const tz = $derived(businessStore.timezone);

let loaded = $state(false);
let forbidden = $state(false);
let loadError = $state<string | null>(null);
let exportsList = $state<DataExport[]>([]);
let grants = $state<SupportGrant[]>([]);

let requesting = $state(false);
let exportError = $state<string | null>(null);
let downloading = $state<string | null>(null);

let hours = $state(24);
let note = $state("");
let granting = $state(false);
let supportError = $state<string | null>(null);
let revokeOpen = $state(false);
let revoking = $state(false);
let revokeError = $state<string | null>(null);

let poll: ReturnType<typeof setTimeout> | null = null;
let gone = false;

const active = $derived(activeGrant(grants));
const pending = $derived(exportsList.find((x) => x.status === "pending") ?? null);

onMount(() => void load());
onDestroy(() => {
  gone = true;
  if (poll) clearTimeout(poll);
});

async function load() {
  loadError = null;
  const [ex, gr] = await Promise.all([api.exports(), api.grants()]);
  loaded = true;
  if (!ex.ok || !gr.ok) {
    const problem = !ex.ok ? ex.problem : !gr.ok ? gr.problem : null;
    if (problem?.status === 403) forbidden = true;
    else if (problem) loadError = exportProblemText(problem);
    return;
  }
  exportsList = ex.data.items;
  grants = gr.data.items;
  if (exportsList.some((x) => x.status === "pending")) watch();
}

/** Asks for the pending export every two seconds until it is settled, then tells the owner. */
function watch() {
  if (poll || gone) return;
  poll = setTimeout(async () => {
    poll = null;
    const current = exportsList.find((x) => x.status === "pending");
    if (!current || gone) return;
    const r = await api.export(current.id);
    if (r.ok) {
      exportsList = exportsList.map((x) => (x.id === r.data.id ? r.data : x));
      if (r.data.status === "ready") toast.success(m.export.readyToast);
      if (r.data.status === "failed") toast.error(m.export.failedToast);
    }
    if (exportsList.some((x) => x.status === "pending")) watch();
  }, 2000);
}

async function requestExport() {
  if (requesting) return;
  requesting = true;
  exportError = null;
  const id = uuidv7();
  let r = await api.requestExport(id);
  if (!r.ok && r.problem.code === "reauth_required") {
    reauthLead = m.export.reauthLead;
    if (await reauth.ask()) r = await api.requestExport(id);
  }
  requesting = false;
  if (!r.ok) {
    if (r.problem.code !== "reauth_required") exportError = exportProblemText(r.problem);
    return;
  }
  const created = r.data;
  exportsList = [created, ...exportsList.filter((x) => x.id !== created.id)];
  watch();
}

async function download(x: DataExport) {
  if (downloading) return;
  downloading = x.id;
  exportError = null;
  const r = await api.download(x.id);
  downloading = null;
  if (!r.ok) {
    exportError = exportProblemText(r.problem);
    return;
  }
  const url = URL.createObjectURL(r.data);
  const a = document.createElement("a");
  a.href = url;
  a.download = zipName(x);
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

async function grant(event: SubmitEvent) {
  event.preventDefault();
  if (granting) return;
  granting = true;
  supportError = null;
  const id = uuidv7();
  let r = await api.grant(id, hours, note);
  if (!r.ok && r.problem.code === "reauth_required") {
    reauthLead = m.support.reauthLead;
    if (await reauth.ask()) r = await api.grant(id, hours, note);
  }
  granting = false;
  if (!r.ok) {
    if (r.problem.code !== "reauth_required") supportError = supportProblemText(r.problem);
    return;
  }
  note = "";
  toast.success(m.support.granted);
  const gr = await api.grants();
  if (gr.ok) grants = gr.data.items;
}

async function revoke() {
  if (!active || revoking) return;
  revoking = true;
  revokeError = null;
  const r = await api.revoke(active.id);
  revoking = false;
  if (!r.ok) {
    revokeError = supportProblemText(r.problem);
    return;
  }
  revokeOpen = false;
  toast.success(m.support.revoked);
  const gr = await api.grants();
  if (gr.ok) grants = gr.data.items;
}
</script>

<svelte:head>
  <title>{m.page.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.page.title} lead={m.page.lead} />

  {#if !loaded}
    <div class="grid gap-2" role="status">
      {#each [0, 1, 2] as n (n)}<Skeleton class="h-16 w-full" />{/each}
    </div>
  {:else if forbidden}
    <Alert><AlertDescription>{m.page.forbidden}</AlertDescription></Alert>
  {:else if loadError}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {loadError}
        <Button size="sm" variant="outline" onclick={() => void load()}>{messages.common.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else}
    <StoragePanel api={filesApi} />
    <div class="grid gap-[14px] lg:grid-cols-2">
      <Panel title={m.export.title} description={m.export.lead} testid="export-panel">
        {#snippet action()}
          <Button size="sm" disabled={requesting || pending !== null} onclick={() => void requestExport()} data-testid="export-start">
            <ArchiveIcon aria-hidden="true" />{requesting ? m.export.starting : m.export.start}
          </Button>
        {/snippet}
        {#if pending}<p class="text-[13px] text-muted-foreground" role="status">{m.export.working}</p>{/if}
        {#if exportError}<Alert variant="destructive" role="alert"><AlertDescription>{exportError}</AlertDescription></Alert>{/if}
        <h3 class="text-[13px] font-medium">{m.export.history}</h3>
        {#if exportsList.length === 0}
          <p class="text-[13px] text-muted-foreground">{m.export.none}</p>
        {:else}
          <ul class="grid divide-y divide-border-2">
            {#each exportsList as x (x.id)}
              {@const state = exportState(x)}
              <li class="flex flex-wrap items-center justify-between gap-2 py-2" data-testid="export-row">
                <span class="grid gap-0.5">
                  <span class="flex items-center gap-2 text-[13px]">
                    <span class="num">{dateTimeIn(x.created_at, tz)}</span>
                    <Badge variant={exportTone(state)}>{exportStateText(state)}</Badge>
                  </span>
                  {#if state === "ready"}
                    <span class="text-xs text-muted-foreground">
                      {fill(m.export.rows, { n: String(totalRows(x)) })} · {fill(m.export.until, { time: dateTimeIn(x.expires_at, tz) })}
                    </span>
                  {:else if state === "failed" && x.error}
                    <span class="text-xs text-destructive-text">{x.error}</span>
                  {/if}
                </span>
                {#if state === "ready"}
                  <Button size="sm" variant="outline" disabled={downloading !== null} onclick={() => void download(x)}>
                    <DownloadSimpleIcon aria-hidden="true" />{downloading === x.id ? m.export.downloading : m.export.download}
                  </Button>
                {/if}
              </li>
            {/each}
          </ul>
        {/if}
      </Panel>

      <Panel title={m.support.title} description={m.support.lead} testid="support-panel">
        {#if active}
          <div class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-muted p-3">
            <span class="flex items-center gap-2 text-[13px]">
              <LifebuoyIcon class="size-4" aria-hidden="true" />
              <Badge variant="success">{m.support.status.active}</Badge>
              {fill(m.support.activeUntil, { time: dateTimeIn(active.expires_at, tz) })}
            </span>
            <Button size="sm" variant="outline" onclick={() => { revokeError = null; revokeOpen = true; }} data-testid="support-revoke">{m.support.revoke}</Button>
          </div>
        {:else}
          <form class="grid gap-3" onsubmit={grant}>
            <label class="grid gap-1 text-[13px] font-medium">
              {m.support.hours}
              <select class="h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring" bind:value={hours}>
                {#each GRANT_HOURS as h (h)}<option value={h}>{fill(m.support.hoursOption, { n: String(h) })}</option>{/each}
              </select>
            </label>
            <label class="grid gap-1 text-[13px] font-medium">
              {m.support.note}
              <Input maxlength={500} bind:value={note} />
            </label>
            {#if supportError}<Alert variant="destructive" role="alert"><AlertDescription>{supportError}</AlertDescription></Alert>{/if}
            <Button type="submit" class="justify-self-start" disabled={granting} data-testid="support-grant">{granting ? m.support.granting : m.support.grant}</Button>
          </form>
        {/if}
        <h3 class="text-[13px] font-medium">{m.support.history}</h3>
        {#if grants.length === 0}
          <p class="text-[13px] text-muted-foreground">{m.support.none}</p>
        {:else}
          <ul class="grid divide-y divide-border-2">
            {#each grants as g (g.id)}
              <li class="grid gap-0.5 py-2 text-[13px]">
                <span class="flex flex-wrap items-center gap-2">
                  <Badge variant={g.status === "active" ? "success" : "secondary"}>{m.support.status[g.status]}</Badge>
                  <span class="num">{dateTimeIn(g.starts_at, tz)} – {dateTimeIn(g.revoked_at ?? g.expires_at, tz)}</span>
                </span>
                <span class="text-xs text-muted-foreground">
                  {#if g.granted_by_name}{fill(m.support.by, { name: g.granted_by_name })}{/if}{#if g.note} · {g.note}{/if}
                </span>
              </li>
            {/each}
          </ul>
        {/if}
      </Panel>
    </div>
  {/if}
</main>

<ConfirmDialog
  bind:open={revokeOpen}
  title={m.support.revokeTitle}
  description={m.support.revokeBody}
  confirmLabel={m.support.revoke}
  destructive
  busy={revoking}
  error={revokeError}
  onconfirm={() => void revoke()}
/>
<ReauthDialog {reauth} lead={reauthLead} />
