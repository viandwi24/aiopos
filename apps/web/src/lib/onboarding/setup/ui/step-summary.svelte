<script lang="ts">
// Step 7: what will be installed, grouped, every row can be unticked; nothing is written before "Terapkan". While and
// after applying, each row shows its own progress; a failed row does not stop the others and gets "Coba lagi".
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { messages } from "#lib";
import { billingStore } from "../../../billing/instance.js";
import { fill } from "../../../catalog/text.js";
import { fullPlan, toggleItem } from "../flow.js";
import type { SetupWizard } from "../state.svelte.js";
import { failureText, groupRows, type Row } from "../summary.js";
import SummaryCategories from "./summary-categories.svelte";

let { wizard }: { wizard: SetupWizard } = $props();
const m = messages.setupUi;
const t = m.summary;

const current = $derived(wizard.current);
const full = $derived(current ? fullPlan(wizard.answers, current) : { items: [], modulesToEnable: [] });
const groups = $derived(current ? groupRows(full, current) : []);
const staffRows = $derived(wizard.answers.staff.created);
const kept = $derived(new Set(wizard.plan?.items.map((i) => i.id) ?? []));
const busy = $derived(wizard.phase === "applying");
const started = $derived(Object.keys(wizard.results).length > 0);
const total = $derived(wizard.plan?.items.length ?? 0);
const doneCount = $derived(Object.values(wizard.results).length);
const failed = $derived(wizard.failedIds.length);
const hasCategories = $derived((wizard.answers.categories ?? []).length > 0);
const nothing = $derived(groups.length === 0 && !hasCategories && staffRows.length === 0);

function toggle(id: string, on: boolean) {
  if (!current) return;
  wizard.setExcluded(toggleItem(full, current, wizard.extras.excluded, id, on));
}

function statusText(id: string): string {
  const r = wizard.results[id];
  if (!r) return busy ? t.status.waiting : "";
  if (r.status === "failed") return fill(t.failedWhy, { why: failureText(r.code) });
  return t.status[r.status];
}

const slugDraft = $state<Record<string, string>>({});
function slugFailed(row: Row): boolean {
  const r = wizard.results[row.id];
  return (
    row.item.kind === "module_input" &&
    row.item.op === "storefront.set_slug" &&
    r?.status === "failed" &&
    (r.code === "slug_taken" || r.code === "invalid_slug")
  );
}
function slugOf(row: Row): string {
  return slugDraft[row.id] ?? (row.item.kind === "module_input" ? String(row.item.values.slug ?? "") : "");
}

function trialOf(key: string): string | null {
  const o = billingStore.overview;
  const b = o?.modules.find((x) => x.key === key);
  return o?.enforced && b?.action === "trial" ? fill(t.trial, { days: b.trial_days }) : null;
}
</script>

<div class="grid gap-4" data-testid="setup-summary">
  {#if nothing}
    <p class="rounded-xl border border-dashed border-input px-4 py-5 text-[14px] text-foreground-2">{t.empty}</p>
  {/if}

  <div class="grid gap-3" role="group" aria-label={m.a11y.summaryList}>
    {#each groups as group (group.id)}
      <section class="grid gap-1 rounded-xl border border-border bg-card p-4" data-testid="summary-group" data-group={group.id}>
        <h2 class="text-[15px] font-semibold">{group.title}</h2>
        <ul class="grid divide-y divide-border-2">
          {#each group.rows as row (row.id)}
            {@const on = kept.has(row.id)}
            <li class="flex items-start gap-3 py-2.5" data-testid="summary-row" data-item={row.id}>
              <input id={`row-${row.id}`} type="checkbox" class="mt-0.5 size-5 shrink-0 accent-[var(--primary)]" checked={on} disabled={busy || started} onchange={(e) => toggle(row.id, e.currentTarget.checked)} />
              <div class="grid min-w-0 flex-1 gap-0.5">
                <label for={`row-${row.id}`} class="text-[14px]">{row.text}</label>
                {#if row.note}<p class="text-[13px] text-muted-foreground">{row.note}</p>{/if}
                {#if row.item.kind === "module_enable" && trialOf(row.item.moduleKey)}<p class="text-[13px] text-muted-foreground">{trialOf(row.item.moduleKey)}</p>{/if}
                {#if wizard.results[row.id]?.status === "failed"}<p class="text-[13px] text-destructive-text">{statusText(row.id)}</p>{/if}
                {#if slugFailed(row) && !busy}
                  <div class="mt-1 flex flex-wrap items-center gap-2" data-testid="slug-retry">
                    <label class="sr-only" for={`slug-${row.id}`}>{t.slugLabel}</label>
                    <input id={`slug-${row.id}`} class="h-11 min-w-0 flex-1 rounded-md border border-border bg-background px-3" value={slugOf(row)} oninput={(e) => (slugDraft[row.id] = e.currentTarget.value)} autocomplete="off" />
                    <Button type="button" size="sm" class="min-h-11" onclick={() => wizard.retryWithSlug(row.id, slugOf(row))}>{t.slugRetry}</Button>
                  </div>
                {/if}
              </div>
              {#if started || busy}
                {@const r = wizard.results[row.id]}
                {#if r && r.status !== "failed"}<Badge variant="success">{statusText(row.id)}</Badge>{:else if !r && on}<Badge variant="secondary">{statusText(row.id)}</Badge>{/if}
              {/if}
            </li>
          {/each}
        </ul>
      </section>
    {/each}

    {#if hasCategories}
      <section class="grid gap-1 rounded-xl border border-border bg-card p-4" data-group="starter">
        <h2 class="text-[15px] font-semibold">{t.groups.starter}</h2>
        <SummaryCategories {wizard} />
      </section>
    {/if}

    {#if staffRows.length > 0}
      <section class="grid gap-1 rounded-xl border border-border bg-card p-4" data-group="staff">
        <h2 class="text-[15px] font-semibold">{t.groups.staff}</h2>
        <ul class="grid gap-1 text-[14px]">{#each staffRows as s (s.id)}<li>{fill(t.staffMade, { name: s.name })}</li>{/each}</ul>
      </section>
    {/if}
  </div>

  <div role="status" class="grid gap-2" aria-label={m.a11y.progress}>
    {#if busy}<p class="text-[14px] text-foreground-2">{m.applying} {fill(t.progress, { done: doneCount, total })}</p>{/if}
    {#if failed > 0 && !busy}
      <Alert variant="destructive"><AlertDescription>{fill(t.partial, { n: failed })}</AlertDescription></Alert>
    {/if}
  </div>

  <div class="sticky bottom-0 z-10 -mx-4 flex flex-wrap items-center gap-2 border-t border-border bg-background px-4 py-3 sm:static sm:mx-0 sm:border-0 sm:bg-transparent sm:px-0 sm:py-0">
    <Button type="button" variant="outline" class="min-h-11" disabled={busy} onclick={() => wizard.back()}>{m.back}</Button>
    {#if failed > 0 && !busy}
      <Button type="button" variant="ghost" class="min-h-11" onclick={() => wizard.finishAnyway()}>{t.finishAnyway}</Button>
      <Button type="button" class="ms-auto min-h-11" onclick={() => wizard.retry()}>{t.retry}</Button>
    {:else}
      <Button type="button" class="ms-auto min-h-11 min-w-28" disabled={busy} onclick={() => wizard.apply()}>{busy ? m.applying : m.apply}</Button>
    {/if}
  </div>
</div>
