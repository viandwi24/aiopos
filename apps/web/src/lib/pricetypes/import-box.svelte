<script lang="ts">
// One file import with a dry run first: pick a file, "Periksa dulu" shows the count and every problem, "Impor" writes.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import { type ImportResult, MAX_BYTES, type PriceTypesApi, priceTypesProblemText } from "./api.js";

let {
  title,
  lead,
  run,
  ondone,
  testid,
}: {
  title: string;
  lead: string;
  run: (file: File, dryRun: boolean, key: string) => ReturnType<PriceTypesApi["importPrices"]>;
  ondone: () => void;
  testid: string;
} = $props();
const s = messages.pricetypes.import;

let file = $state<File | null>(null);
let error = $state<string | null>(null);
let result = $state<ImportResult | null>(null);
let busy = $state(false);

function choose(e: Event & { currentTarget: HTMLInputElement }) {
  file = e.currentTarget.files?.[0] ?? null;
  result = null;
  error = file && file.size > MAX_BYTES ? s.tooBig : null;
}

async function go(dryRun: boolean) {
  if (!file) {
    error = s.noFile;
    return;
  }
  if (error || busy) return;
  busy = true;
  const answer = await run(file, dryRun, uuidv7());
  busy = false;
  if (!answer.ok) {
    error = priceTypesProblemText(answer.problem);
    return;
  }
  error = null;
  result = answer.data;
  if (!dryRun && answer.data.committed) ondone();
}

const line = $derived.by(() => {
  if (!result) return null;
  const counts = {
    changed: String(result.changed),
    unchanged: String(result.unchanged),
    total: String(result.total_rows),
  };
  if (result.errors.length > 0) return null;
  return fill(result.dry_run ? s.checked : s.result, counts);
});
</script>

<div class="grid gap-2 rounded-xl border border-border bg-card p-4" data-testid={testid}>
  <h3 class="text-[15px] font-semibold">{title}</h3>
  <p class="max-w-xl text-[13px] text-muted-foreground">{lead}</p>
  <input type="file" accept=".xlsx,.csv" aria-label={s.choose} onchange={choose} class="text-[13px]" data-testid="{testid}-file" />
  <div class="flex gap-2">
    <Button variant="outline" disabled={busy || !file} onclick={() => go(true)}>{s.check}</Button>
    <Button disabled={busy || !file} onclick={() => go(false)} data-testid="{testid}-run">{s.run}</Button>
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
    <p class="text-[13px]" data-testid="{testid}-result">{result?.changed === 0 ? s.nothing : line}</p>
  {/if}
</div>
