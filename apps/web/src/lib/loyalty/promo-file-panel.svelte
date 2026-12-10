<script lang="ts">
// Impor dan ekspor promo (PAR-23): download the promos or a template as a spreadsheet, edit, and read the file back.
// A name that already exists changes that promo; a new name makes one. One wrong row writes nothing.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import { type LoyaltyApi, loyaltyProblemText, MAX_IMPORT_BYTES, type PromosImportResult } from "./api.js";

let { api, onchanged }: { api: LoyaltyApi; onchanged: () => void } = $props();
const s = messages.loyalty.promoFile;

let file = $state<File | null>(null);
let result = $state<PromosImportResult | null>(null);
let error = $state<string | null>(null);
let busy = $state(false);

function save(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

async function download(kind: "template" | "export", format: "xlsx" | "csv") {
  const answer = kind === "template" ? await api.promosTemplate(format) : await api.exportPromos(format);
  if (!answer.ok) {
    toast.error(loyaltyProblemText(answer.problem));
    return;
  }
  save(answer.data as unknown as Blob, `${kind === "template" ? "templat-impor-promo" : "promo"}.${format}`);
}

function choose(e: Event & { currentTarget: HTMLInputElement }) {
  file = e.currentTarget.files?.[0] ?? null;
  result = null;
  error = file && file.size > MAX_IMPORT_BYTES ? s.tooBig : null;
}

async function go(dryRun: boolean) {
  if (busy) return;
  if (!file) {
    error = s.noFile;
    return;
  }
  if (error) return;
  busy = true;
  const answer = await api.importPromos(file, dryRun, uuidv7());
  busy = false;
  if (!answer.ok) {
    error = loyaltyProblemText(answer.problem);
    return;
  }
  error = null;
  result = answer.data;
  if (!dryRun && answer.data.committed) onchanged();
}

const line = $derived.by(() => {
  if (!result || result.errors.length > 0) return null;
  if (result.created + result.updated === 0) return s.nothing;
  return fill(result.dry_run ? s.checked : s.done, {
    created: String(result.created),
    updated: String(result.updated),
    unchanged: String(result.unchanged),
  });
});
</script>

<section class="grid gap-2 rounded-xl border border-border bg-card p-4" data-testid="promo-file">
  <h3 class="text-[15px] font-semibold">{s.title}</h3>
  <p class="text-[13px] text-muted-foreground">{s.lead}</p>
  <div class="flex flex-wrap gap-2">
    <Button variant="outline" size="sm" onclick={() => download("export", "xlsx")} data-testid="promo-export">{s.export}</Button>
    <Button variant="outline" size="sm" onclick={() => download("template", "xlsx")} data-testid="promo-template">{s.template}</Button>
  </div>
  <input type="file" accept=".xlsx,.csv" aria-label={s.file} onchange={choose} class="text-[13px]" data-testid="promo-import-file" />
  <div class="flex gap-2">
    <Button variant="outline" size="sm" disabled={busy || !file} onclick={() => go(true)}>{s.check}</Button>
    <Button size="sm" disabled={busy || !file} onclick={() => go(false)} data-testid="promo-import-run">{s.run}</Button>
  </div>
  {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
  {#if result && result.errors.length > 0}
    <Alert variant="destructive" role="alert">
      <AlertDescription>
        <ul class="grid gap-0.5">
          {#each result.errors.slice(0, 20) as e (`${e.row}-${e.column}-${e.code}`)}
            <li>{fill(s.rowError, { row: String(e.row), column: e.column, message: e.message })}</li>
          {/each}
        </ul>
      </AlertDescription>
    </Alert>
  {:else if line}
    <p class="text-[13px]" data-testid="promo-import-result">{line}</p>
  {/if}
</section>
