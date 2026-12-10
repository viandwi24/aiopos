<script lang="ts">
// Pengaturan: the consent wording the customer is shown and the line at the end of every message. The defaults
// are placeholders, flagged as not reviewed until the owner saves their own.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { toast } from "@pos/ui/ui/sonner";
import { onMount } from "svelte";
import { messages } from "#lib";
import { type BroadcastApi, broadcastProblemText, type Settings } from "./api.js";

let {
  api,
  canManage,
  onproblem,
}: { api: BroadcastApi; canManage: boolean; onproblem: (p: unknown) => void } = $props();
const s = messages.broadcast.settings;

let loaded = $state<Settings | null>(null);
let wording = $state("");
let footer = $state("");
let formError = $state<string | null>(null);
let busy = $state(false);

onMount(() => void load());

async function load() {
  const result = await api.settings();
  if (!result.ok) {
    onproblem(result.problem);
    return;
  }
  loaded = result.data;
  wording = result.data.consent_wording;
  footer = result.data.footer;
}

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  formError = null;
  if (wording.trim() === "" || footer.trim() === "" || !footer.includes("{tautan_berhenti}")) {
    formError = s.invalid;
    return;
  }
  busy = true;
  const result = await api.saveSettings({ consent_wording: wording.trim(), footer: footer.trim() });
  busy = false;
  if (!result.ok) {
    formError = broadcastProblemText(result.problem);
    return;
  }
  loaded = result.data;
  toast.success(s.saved);
}

const area =
  "min-h-20 w-full rounded-md border border-input bg-card px-3 py-2 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring";
</script>

<form class="grid max-w-xl content-start gap-4" onsubmit={submit} novalidate data-testid="broadcast-settings">
  <p class="text-[14px] text-foreground-2">{s.lead}</p>
  {#if loaded?.is_default}
    <Alert data-testid="broadcast-default-note"><AlertDescription>{s.reviewNote}</AlertDescription></Alert>
  {/if}
  {#if formError}
    <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
  {/if}
  <div class="grid gap-1.5">
    <label for="bc-wording" class="text-[13px] font-medium text-foreground">{s.wording}</label>
    <textarea id="bc-wording" rows="3" maxlength={600} class={area} disabled={!canManage} bind:value={wording} data-testid="broadcast-wording"></textarea>
    <p class="text-[13px] text-muted-foreground">{s.wordingHint}</p>
  </div>
  <div class="grid gap-1.5">
    <label for="bc-footer" class="text-[13px] font-medium text-foreground">{s.footer}</label>
    <textarea id="bc-footer" rows="2" maxlength={300} class={area} disabled={!canManage} bind:value={footer} data-testid="broadcast-footer"></textarea>
    <p class="text-[13px] text-muted-foreground">{s.footerHint}</p>
  </div>
  {#if canManage}
    <div><Button type="submit" disabled={busy} data-testid="broadcast-settings-save">{busy ? messages.common.saving : s.save}</Button></div>
  {/if}
</form>
