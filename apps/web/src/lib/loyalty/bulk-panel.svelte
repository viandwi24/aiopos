<script lang="ts">
// Atur massal (PAR-12): import or set points from a file, reset every balance, switch the listed members on or off.
// Nothing is overwritten or deleted: each change is a correction row with the reason typed here.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import {
  type LoyaltyApi,
  loyaltyProblemText,
  MAX_IMPORT_BYTES,
  type Member,
  type PointsImportResult,
} from "./api.js";

let { api, shown, onchanged }: { api: LoyaltyApi; shown: Member[]; onchanged: () => void } = $props();
const s = messages.loyalty.bulk;

let file = $state<File | null>(null);
let mode = $state<"set" | "add">("set");
let note = $state("");
let result = $state<PointsImportResult | null>(null);
let error = $state<string | null>(null);
let busy = $state(false);
let resetNote = $state("");
let resetError = $state<string | null>(null);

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
  if (note.trim() === "") {
    error = s.noNote;
    return;
  }
  if (error) return;
  busy = true;
  const answer = await api.importPoints(file, mode, note.trim(), dryRun, uuidv7());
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
  if (result.changed === 0) return s.nothing;
  return fill(result.dry_run ? s.checked : s.done, {
    changed: String(result.changed),
    unchanged: String(result.unchanged),
    points: String(result.points),
  });
});

async function template() {
  const answer = await api.importTemplate("xlsx");
  if (!answer.ok) {
    toast.error(loyaltyProblemText(answer.problem));
    return;
  }
  const url = URL.createObjectURL(answer.data as unknown as Blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = "templat-impor-poin.xlsx";
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

async function reset() {
  if (busy) return;
  if (resetNote.trim() === "") {
    resetError = s.noNote;
    return;
  }
  if (!confirm(s.resetConfirm)) return;
  busy = true;
  const answer = await api.resetPoints(uuidv7(), resetNote.trim());
  busy = false;
  if (!answer.ok) {
    resetError = loyaltyProblemText(answer.problem);
    return;
  }
  resetError = null;
  resetNote = "";
  toast.success(
    fill(s.resetDone, {
      customers: String(answer.data.customers),
      points: String(answer.data.points_removed),
    }),
  );
  onchanged();
}

async function switchShown(active: boolean) {
  if (busy || shown.length === 0) return;
  busy = true;
  const answer = await api.setMembersActive(
    shown.slice(0, 1000).map((m) => m.customer_id),
    active,
  );
  busy = false;
  if (!answer.ok) {
    toast.error(loyaltyProblemText(answer.problem));
    return;
  }
  toast.success(fill(s.activeDone, { changed: String(answer.data.changed) }));
  onchanged();
}
</script>

<div class="grid gap-3 md:grid-cols-2" data-testid="loyalty-bulk">
  <section class="grid content-start gap-2 rounded-xl border border-border bg-card p-4" data-testid="points-import">
    <h3 class="text-[15px] font-semibold">{s.importTitle}</h3>
    <p class="text-[13px] text-muted-foreground">{s.importLead}</p>
    <div><Button variant="outline" size="sm" onclick={template} data-testid="points-template">{s.template}</Button></div>
    <label class="flex items-center gap-2 text-[14px]"><input type="radio" value="set" bind:group={mode} />{s.modeSet}</label>
    <label class="flex items-center gap-2 text-[14px]"><input type="radio" value="add" bind:group={mode} />{s.modeAdd}</label>
    <Input placeholder={s.notePlaceholder} aria-label={s.note} maxlength={200} bind:value={note} data-testid="points-import-note" />
    <input type="file" accept=".xlsx,.csv" aria-label={s.file} onchange={choose} class="text-[13px]" data-testid="points-import-file" />
    <div class="flex gap-2">
      <Button variant="outline" disabled={busy || !file} onclick={() => go(true)}>{s.check}</Button>
      <Button disabled={busy || !file} onclick={() => go(false)} data-testid="points-import-run">{s.run}</Button>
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
      <p class="text-[13px]" data-testid="points-import-result">{line}</p>
    {/if}
  </section>

  <div class="grid content-start gap-3">
    <section class="grid gap-2 rounded-xl border border-border bg-card p-4" data-testid="points-active">
      <h3 class="text-[15px] font-semibold">{s.activeTitle}</h3>
      <p class="text-[13px] text-muted-foreground">{s.activeLead}</p>
      <div class="flex gap-2">
        <Button variant="outline" disabled={busy || shown.length === 0} onclick={() => switchShown(true)} data-testid="members-activate">{s.activate}</Button>
        <Button variant="outline" disabled={busy || shown.length === 0} onclick={() => switchShown(false)} data-testid="members-deactivate">{s.deactivate}</Button>
      </div>
    </section>
    <section class="grid gap-2 rounded-xl border border-border bg-card p-4" data-testid="points-reset">
      <h3 class="text-[15px] font-semibold">{s.resetTitle}</h3>
      <p class="text-[13px] text-muted-foreground">{s.resetLead}</p>
      <Input placeholder={s.resetNotePlaceholder} aria-label={s.resetNote} maxlength={200} bind:value={resetNote} data-testid="points-reset-note" />
      {#if resetError}<p class="text-[13px] text-destructive-text" role="alert">{resetError}</p>{/if}
      <div><Button variant="destructive" disabled={busy} onclick={reset} data-testid="points-reset-run">{s.resetRun}</Button></div>
    </section>
  </div>
</div>
