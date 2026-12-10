<script lang="ts">
// Business logo picker for the receipt tab (PAR-01). Needs settings.manage. Unlike a product photo the logo is
// attached at once (PUT /settings/logo): it is a setting of its own, not part of the form's Save.
import { Button } from "@pos/ui/ui/button";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { type FilesApi } from "./api.js";
import { filesProblemText } from "./errors.js";
import FileImage from "./file-image.svelte";
import { checkImage, DEFAULT_MAX_BYTES, formatBytes } from "./rules.js";

type Props = {
  api: FilesApi;
  /** The logo now attached; null for none. Updated here after the server accepted the change. */
  value: string | null;
  disabled?: boolean;
};

let { api, value = $bindable(), disabled = false }: Props = $props();

const t = messages.files.logo;
const e = messages.files.errors;

let busy = $state(false);
let error = $state<string | null>(null);
let input = $state<HTMLInputElement | null>(null);

async function take(file: File | undefined) {
  if (!file || busy || disabled) return;
  error = null;
  const problem = checkImage(file);
  if (problem) {
    error = problem === "type" ? e.type : fill(e.tooLarge, { max: formatBytes(DEFAULT_MAX_BYTES) });
    return;
  }
  busy = true;
  const up = await api.upload(file, "logo");
  if (!up.ok) {
    busy = false;
    error = filesProblemText(up.problem, DEFAULT_MAX_BYTES);
    return;
  }
  const set = await api.setLogo(up.data.id);
  busy = false;
  if (!set.ok) {
    error = filesProblemText(set.problem, DEFAULT_MAX_BYTES);
    return;
  }
  value = up.data.id;
  toast.success(t.saved);
}

async function remove() {
  if (busy) return;
  error = null;
  busy = true;
  const set = await api.setLogo(null);
  busy = false;
  if (!set.ok) {
    error = filesProblemText(set.problem, DEFAULT_MAX_BYTES);
    return;
  }
  value = null;
  toast.success(t.removed);
}

function onPick(event: Event) {
  const el = event.currentTarget as HTMLInputElement;
  void take(el.files?.[0]);
  el.value = "";
}
</script>

<div class="grid gap-2" data-testid="logo-field">
  <span class="text-[13px] font-medium">{t.label}</span>
  <div class="flex items-center gap-3">
    <div class="grid size-16 shrink-0 place-items-center overflow-hidden rounded-md border border-border bg-secondary text-xs text-muted-foreground">
      {#if value}
        <FileImage {api} fileId={value} alt={t.alt} class="size-16 object-contain" />
      {:else}
        <span class="px-1 text-center">{t.none}</span>
      {/if}
    </div>
    <div class="flex flex-wrap gap-2">
      <input bind:this={input} type="file" accept="image/jpeg,image/png" class="sr-only" tabindex="-1" aria-label={t.choose} data-testid="logo-input" onchange={onPick} />
      <Button type="button" size="sm" variant="outline" disabled={busy || disabled} onclick={() => input?.click()}>
        {busy ? t.uploading : value ? t.replace : t.choose}
      </Button>
      {#if value}
        <Button type="button" size="sm" variant="ghost" disabled={busy || disabled} onclick={remove}>{t.remove}</Button>
      {/if}
    </div>
  </div>
  <p class="text-xs text-muted-foreground">{fill(t.hint, { max: formatBytes(DEFAULT_MAX_BYTES) })}</p>
  {#if error}
    <p class="text-xs text-destructive-text" role="alert">{error}</p>
  {/if}
</div>
