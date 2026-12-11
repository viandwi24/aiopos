<script lang="ts">
// Step 3: documents. Type and size are checked here with the server's limits (PDF, JPEG, PNG; 5 MB, akta 15 MB); the
// file goes to Piti as it is and is not kept by us. The list shows what Piti already holds (names only).
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import Panel from "../ui/panel.svelte";
import Select from "../ui/select.svelte";
import type { PitiApi, Verification } from "./api.js";
import { pitiProblemText } from "./errors.js";
import { documentError, maxDocMb } from "./rules.js";

let {
  api,
  verification,
  onsaved,
}: { api: PitiApi; verification: Verification | null; onsaved: (v: Verification) => void } = $props();

const m = messages.piti.documents;
const KINDS = Object.keys(m.kinds);
let kind = $state("ktp");
let file = $state<File | null>(null);
let input = $state<HTMLInputElement | null>(null);
let busy = $state(false);
let error = $state<string | null>(null);
let done = $state(false);

async function upload(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  done = false;
  error = documentError(kind, file);
  if (error !== null || file === null) return;
  busy = true;
  const r = await api.uploadDocument(kind, file);
  busy = false;
  if (!r.ok) {
    error = pitiProblemText(r.problem);
    return;
  }
  file = null;
  if (input) input.value = "";
  done = true;
  onsaved(r.data);
}
</script>

<Panel title={m.title} description={m.lead} testid="piti-documents">
  <form class="grid gap-3 sm:grid-cols-[1fr_1fr_auto] sm:items-end" onsubmit={upload}>
    <Select label={m.kind} bind:value={kind} data-testid="doc-kind">
      {#each KINDS as k (k)}<option value={k}>{m.kinds[k]}</option>{/each}
    </Select>
    <label class="grid gap-1.5 text-[13px] font-medium">
      {m.file}
      <input
        bind:this={input}
        type="file"
        accept=".pdf,.jpg,.jpeg,.png,application/pdf,image/jpeg,image/png"
        class="block w-full text-[13px] file:mr-3 file:rounded-md file:border file:border-input file:bg-card file:px-3 file:py-1.5"
        onchange={(e) => (file = e.currentTarget.files?.[0] ?? null)}
        data-testid="doc-file"
      />
      <span class="text-xs font-normal text-muted-foreground">{fill(m.rule, { size: maxDocMb(kind) })}</span>
    </label>
    <Button type="submit" disabled={busy} data-testid="doc-upload">{busy ? m.uploading : m.upload}</Button>
  </form>
  {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
  {#if done}<p class="text-[13px] text-foreground-2" role="status">{m.uploaded}</p>{/if}
  {#if !verification || verification.documents.length === 0}
    <p class="text-[13px] text-muted-foreground">{m.none}</p>
  {:else}
    <ul class="grid divide-y divide-border-2" data-testid="doc-list">
      {#each verification.documents as d (d.id)}
        <li class="flex flex-wrap items-center justify-between gap-2 py-2 text-[13px]">
          <span class="font-medium">{m.kinds[d.kind] ?? d.kind}</span>
          <span class="text-muted-foreground">{d.filename}</span>
        </li>
      {/each}
    </ul>
  {/if}
</Panel>
