<script lang="ts">
// Product photo picker (PAR-01): choose or drag a JPEG or PNG, see it, replace or remove it. The upload happens when
// a file is chosen (the server shrinks it and strips metadata); the product only points at it when it is saved, so
// cancelling the sheet changes nothing. A product without a photo is a normal product.
import { Button } from "@pos/ui/ui/button";
import ImageIcon from "phosphor-svelte/lib/Image";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { type FilesApi } from "./api.js";
import { filesProblemText } from "./errors.js";
import FileImage from "./file-image.svelte";
import { checkImage, DEFAULT_MAX_BYTES, formatBytes } from "./rules.js";

type Props = {
  api: FilesApi;
  /** The id of the chosen photo; "" for none. */
  value: string;
  /** The id the product has saved, to tell a pending change from the saved state. */
  saved?: string;
  name?: string;
  disabled?: boolean;
};

let { api, value = $bindable(), saved = "", name = "", disabled = false }: Props = $props();

const t = messages.files.photo;
const e = messages.files.errors;

let busy = $state(false);
let error = $state<string | null>(null);
let dragging = $state(false);
let input = $state<HTMLInputElement | null>(null);

const pending = $derived(value !== saved);

async function take(file: File | undefined) {
  if (!file || busy || disabled) return;
  error = null;
  const problem = checkImage(file);
  if (problem) {
    error = problem === "type" ? e.type : fill(e.tooLarge, { max: formatBytes(DEFAULT_MAX_BYTES) });
    return;
  }
  busy = true;
  const result = await api.upload(file, "product_image");
  busy = false;
  if (!result.ok) {
    error = filesProblemText(result.problem, DEFAULT_MAX_BYTES);
    return;
  }
  value = result.data.id;
}

function onPick(event: Event) {
  const el = event.currentTarget as HTMLInputElement;
  void take(el.files?.[0]);
  el.value = "";
}

function onDrop(event: DragEvent) {
  event.preventDefault();
  dragging = false;
  void take(event.dataTransfer?.files?.[0]);
}
</script>

<div class="grid gap-2" data-testid="photo-field">
  <span class="text-[13px] font-medium">{t.label}</span>
  <div
    class="flex items-center gap-3 rounded-lg border border-dashed p-3 {dragging ? 'border-primary bg-secondary' : 'border-input'}"
    role="group"
    aria-label={t.label}
    ondragover={(event) => {
      event.preventDefault();
      if (!disabled) dragging = true;
    }}
    ondragleave={() => (dragging = false)}
    ondrop={onDrop}
  >
    <div class="grid size-16 shrink-0 place-items-center overflow-hidden rounded-md bg-secondary text-muted-foreground">
      {#if value}
        <FileImage {api} fileId={value} alt={fill(t.preview, { name })} class="size-16 object-cover" />
      {:else}
        <ImageIcon class="size-6" aria-hidden="true" />
      {/if}
    </div>
    <div class="grid min-w-0 gap-1.5">
      <p class="text-xs text-muted-foreground">{busy ? t.uploading : value ? "" : t.drop}</p>
      <div class="flex flex-wrap gap-2">
        <input
          bind:this={input}
          type="file"
          accept="image/jpeg,image/png"
          class="sr-only"
          tabindex="-1"
          aria-label={t.choose}
          data-testid="photo-input"
          onchange={onPick}
        />
        <Button type="button" size="sm" variant="outline" disabled={busy || disabled} onclick={() => input?.click()}>
          {value ? t.replace : t.choose}
        </Button>
        {#if value}
          <Button type="button" size="sm" variant="ghost" disabled={busy || disabled} onclick={() => (value = "")}>{t.remove}</Button>
        {/if}
      </div>
    </div>
  </div>
  <p class="text-xs text-muted-foreground">{fill(t.hint, { max: formatBytes(DEFAULT_MAX_BYTES) })}</p>
  {#if pending && !busy}
    <p class="text-xs text-muted-foreground" data-testid="photo-pending">{value ? t.pending : t.removed}</p>
  {/if}
  {#if error}
    <p class="text-xs text-destructive-text" role="alert">{error}</p>
  {/if}
</div>
