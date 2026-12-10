<script lang="ts">
// Grup dan aturan: groups with a default percent, and per group the rules (all, category, product). One sheet
// edits a group and its rules; a group is archived, never deleted.
import { Field, formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import HandCoinsIcon from "phosphor-svelte/lib/HandCoins";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { CatalogApi } from "#lib/catalog/api.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { parseRupiah } from "#lib/catalog/price.js";
import { fill } from "#lib/catalog/text.js";
import {
  type CommissionGroup,
  type CommissionGroupDetail,
  commissionProblemText,
  type RuleInput,
} from "#lib/commission/api.js";
import Gate from "#lib/commission/gate.svelte";
import { commissionApi as api } from "#lib/commission/instance.js";
import { parsePercent, percentText } from "#lib/commission/pure.js";
import { uuidv7 } from "#lib/ids.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import Select from "#lib/ui/select.svelte";

const m = messages.commission;
const g = m.groups;
const catalog = new CatalogApi(makeApiClient(), () => session.businessId);

let groups = $state<CommissionGroup[]>([]);
let withArchived = $state(false);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);

let open = $state(false);
let editing = $state<CommissionGroupDetail | null>(null); // null = a new group
let newId = $state(uuidv7());
let name = $state("");
let rate = $state("");
let archived = $state(false);
let busy = $state(false);
let formError = $state<string | null>(null);

let scope = $state<RuleInput["scope"]>("category");
let target = $state("");
let ruleRate = $state("");
let search = $state("");
let categories = $state<{ id: string; name: string }[]>([]);
let products = $state<{ id: string; name: string }[]>([]);
let catalogLoaded = false;
let tierRows = $state<{ base: string; rate: string }[]>([]);

const shownProducts = $derived(
  products
    .filter((p) => search.trim() === "" || p.name.toLowerCase().includes(search.trim().toLowerCase()))
    .slice(0, 200),
);

onMount(() => void load());

async function load() {
  loading = true;
  const a = await api.groups(withArchived);
  loading = false;
  if (!a.ok) {
    problem = a.problem;
    return;
  }
  problem = null;
  groups = a.data.items;
}

async function loadCatalog() {
  if (catalogLoaded) return;
  catalogLoaded = true;
  const c = await catalog.listCategories();
  if (c.ok)
    categories = (c.data.items ?? []).filter((x) => !x.archived).map((x) => ({ id: x.id, name: x.name }));
  const all: { id: string; name: string }[] = [];
  let cursor: string | null = null;
  for (let i = 0; i < 20; i++) {
    const p = await catalog.listProducts({ cursor });
    if (!p.ok) break;
    all.push(...(p.data.items ?? []).map((x) => ({ id: x.id, name: x.name })));
    cursor = p.data.next_cursor ?? null;
    if (!cursor) break;
  }
  products = all;
}

function openNew() {
  editing = null;
  newId = uuidv7();
  name = "";
  rate = "";
  archived = false;
  formError = null;
  open = true;
}

async function openEdit(id: string) {
  const a = await api.group(id);
  if (!a.ok) {
    toast.error(commissionProblemText(a.problem));
    return;
  }
  setEditing(a.data);
  formError = null;
  scope = "category";
  target = "";
  ruleRate = "";
  search = "";
  open = true;
  void loadCatalog();
}

function setEditing(d: CommissionGroupDetail) {
  editing = d;
  tierRows = (d.tiers ?? []).map((t) => ({ base: String(t.min_base), rate: percentText(t.bonus_rate_bp) }));
  name = d.group.name;
  rate = percentText(d.group.rate_bp);
  archived = d.group.archived;
}

async function save(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  const bp = parsePercent(rate);
  if (name.trim() === "" || name.trim().length > 80) {
    formError = g.nameInvalid;
    return;
  }
  if (bp === null) {
    formError = m.percent.invalid;
    return;
  }
  formError = null;
  busy = true;
  const a = editing
    ? await api.updateGroup(editing.group.id, { name: name.trim(), rate_bp: bp, archived })
    : await api.createGroup({ id: newId, name: name.trim(), rate_bp: bp });
  busy = false;
  if (!a.ok) {
    formError = commissionProblemText(a.problem);
    return;
  }
  toast.success(g.saved);
  if (editing) setEditing(a.data);
  else {
    setEditing(a.data);
    void loadCatalog();
  }
  void load();
}

async function addRule() {
  if (!editing || busy) return;
  const bp = parsePercent(ruleRate);
  if (bp === null) {
    formError = m.percent.invalid;
    return;
  }
  if (scope !== "all" && target === "") {
    formError = g.ruleInvalid;
    return;
  }
  formError = null;
  busy = true;
  const a = await api.putRule(editing.group.id, {
    scope,
    target_id: scope === "all" ? null : target,
    rate_bp: bp,
  });
  busy = false;
  if (!a.ok) {
    formError = commissionProblemText(a.problem);
    return;
  }
  toast.success(g.ruleSaved);
  ruleRate = "";
  const d = await api.group(editing.group.id);
  if (d.ok) editing = d.data;
  void load();
}

async function removeRule(id: string) {
  if (!editing || busy) return;
  busy = true;
  const a = await api.deleteRule(editing.group.id, id);
  busy = false;
  if (!a.ok) {
    formError = commissionProblemText(a.problem);
    return;
  }
  toast.success(g.ruleRemoved);
  const d = await api.group(editing.group.id);
  if (d.ok) editing = d.data;
  void load();
}

async function saveTiers() {
  if (!editing || busy) return;
  const tiers: { min_base: number; bonus_rate_bp: number }[] = [];
  for (const row of tierRows) {
    const base = parseRupiah(row.base);
    const bp = parsePercent(row.rate);
    if (base === null || base < 1 || bp === null || bp < 1) {
      formError = g.tiersInvalid;
      return;
    }
    tiers.push({ min_base: base, bonus_rate_bp: bp });
  }
  formError = null;
  busy = true;
  const a = await api.putTiers(editing.group.id, tiers);
  busy = false;
  if (!a.ok) {
    formError = commissionProblemText(a.problem);
    return;
  }
  toast.success(g.tiersSaved);
  const d = await api.group(editing.group.id);
  if (d.ok) setEditing(d.data);
}

function ruleLabel(r: { scope: string; target_name?: string | null }) {
  if (r.scope === "all") return g.scope.all;
  return `${r.scope === "category" ? g.scope.category : g.scope.product}: ${r.target_name ?? g.unknownTarget}`;
}
</script>

<div class="flex flex-wrap items-center justify-between gap-3">
  <p class="max-w-2xl text-[14px] text-foreground-2">{g.lead}</p>
  <div class="flex items-center gap-3">
    <label class="flex items-center gap-2 text-[13px]"><input type="checkbox" bind:checked={withArchived} onchange={() => void load()} />{g.showArchived}</label>
    <Button onclick={openNew} data-testid="commission-group-add">{g.add}</Button>
  </div>
</div>

{#if problem}
  <Gate {problem} />
{:else if loading}
  <div class="grid gap-2" aria-label={m.loading}><Skeleton class="h-16" /><Skeleton class="h-16" /></div>
{:else if groups.length === 0}
  <EmptyState icon={HandCoinsIcon} title={g.empty} description={g.emptyLead} testid="commission-groups-empty" />
{:else}
  <ul class="grid gap-2">
    {#each groups as grp (grp.id)}
      <li class="flex flex-wrap items-center gap-3 rounded-xl border border-border bg-card px-4 py-3" data-testid={`commission-group-${grp.id}`}>
        <div class="grid min-w-0 flex-1 gap-0.5">
          <span class="text-[15px] font-medium">{grp.name}{#if grp.archived} <Badge variant="secondary">{g.archived}</Badge>{/if}</span>
          <span class="text-[13px] text-muted-foreground">
            {g.defaultRate} {percentText(grp.rate_bp)}% · {fill(g.members, { n: grp.member_count })} · {fill(g.rules, { n: grp.rule_count })}
          </span>
        </div>
        <Button size="sm" variant="outline" onclick={() => void openEdit(grp.id)}>{g.open}</Button>
      </li>
    {/each}
  </ul>
{/if}

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-lg">
    <SheetHeader><SheetTitle>{editing ? g.sheetEdit : g.sheetNew}</SheetTitle></SheetHeader>
    <div class="grid content-start gap-5 px-[22px] pb-[22px]">
      {#if formError}<Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>{/if}
      <form class="grid gap-3" onsubmit={save} novalidate data-testid="commission-group-form">
        <Field label={g.name} placeholder={g.namePlaceholder} maxlength={80} autocomplete="off" bind:value={name} data-testid="commission-group-name" />
        <Field label={g.defaultRate} hint={m.percent.hint} inputmode="decimal" autocomplete="off" class="[&_input]:font-mono" bind:value={rate} data-testid="commission-group-rate" />
        {#if editing}
          <label class="flex items-start gap-2 text-[13px]"><input type="checkbox" class="mt-0.5" bind:checked={archived} /><span><span class="font-medium">{g.archive}</span><br /><span class="text-muted-foreground">{g.archiveHint}</span></span></label>
        {/if}
        <div><Button type="submit" disabled={busy} data-testid="commission-group-save">{g.save}</Button></div>
      </form>

      {#if editing}
        <section class="grid gap-3 border-t border-border pt-4" data-testid="commission-rules">
          <div class="grid gap-1"><h3 class="text-[15px] font-semibold">{g.rulesTitle}</h3><p class="text-[13px] text-muted-foreground">{g.rulesLead}</p></div>
          {#if editing.rules.length === 0}
            <p class="text-[13px] text-muted-foreground">{g.rulesEmpty}</p>
          {:else}
            <ul class="grid gap-1.5">
              {#each editing.rules as rule (rule.id)}
                <li class="flex items-center gap-3 rounded-lg border border-border px-3 py-2 text-[13px]">
                  <span class="min-w-0 flex-1 truncate">{ruleLabel(rule)}</span>
                  <span class="font-mono">{percentText(rule.rate_bp)}%</span>
                  <Button size="sm" variant="ghost" disabled={busy} onclick={() => void removeRule(rule.id)}>{g.removeRule}</Button>
                </li>
              {/each}
            </ul>
          {/if}
          <div class="grid gap-3 rounded-lg bg-secondary/50 p-3">
            <Select label={g.scopeLabel} bind:value={scope} onchange={() => { target = ""; }} data-testid="commission-rule-scope">
              <option value="category">{g.scope.category}</option>
              <option value="product">{g.scope.product}</option>
              <option value="all">{g.scope.all}</option>
            </Select>
            {#if scope === "category"}
              <Select label={g.targetCategory} bind:value={target} data-testid="commission-rule-target">
                <option value="">{g.pick}</option>
                {#each categories as c (c.id)}<option value={c.id}>{c.name}</option>{/each}
              </Select>
            {:else if scope === "product"}
              <Field label={g.searchProduct} autocomplete="off" bind:value={search} />
              <Select label={g.targetProduct} bind:value={target} data-testid="commission-rule-target">
                <option value="">{g.pick}</option>
                {#each shownProducts as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
              </Select>
            {/if}
            <Field label={m.percent.label} hint={m.percent.hint} inputmode="decimal" autocomplete="off" class="[&_input]:font-mono" bind:value={ruleRate} data-testid="commission-rule-rate" />
            <div><Button variant="outline" disabled={busy} onclick={() => void addRule()} data-testid="commission-rule-add">{g.addRule}</Button></div>
          </div>
          <p class="text-[12px] text-muted-foreground">{g.rounding}</p>
        </section>

        <section class="grid gap-3 border-t border-border pt-4" data-testid="commission-tiers">
          <div class="grid gap-1"><h3 class="text-[15px] font-semibold">{g.tiersTitle}</h3><p class="text-[13px] text-muted-foreground">{g.tiersLead}</p></div>
          {#if tierRows.length === 0}
            <p class="text-[13px] text-muted-foreground">{g.tiersEmpty}</p>
          {/if}
          {#each tierRows as row, i (i)}
            <div class="grid grid-cols-[1fr_7rem_auto] items-end gap-2">
              <Field label={g.tierBase} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={row.base} data-testid={`commission-tier-base-${i}`} />
              <Field label={g.tierRate} inputmode="decimal" autocomplete="off" class="[&_input]:font-mono" bind:value={row.rate} data-testid={`commission-tier-rate-${i}`} />
              <Button size="sm" variant="ghost" onclick={() => (tierRows = tierRows.filter((_, j) => j !== i))}>{g.tierRemove}</Button>
            </div>
            {#if parseRupiah(row.base) !== null && parsePercent(row.rate) !== null}
              <p class="-mt-1 text-[12px] text-muted-foreground">{fill(g.tierLine, { base: formatIDR(parseRupiah(row.base) ?? 0), rate: row.rate })}</p>
            {/if}
          {/each}
          <div class="flex gap-2">
            <Button variant="outline" disabled={busy || tierRows.length >= 10} onclick={() => (tierRows = [...tierRows, { base: "", rate: "" }])} data-testid="commission-tier-add">{g.tierAdd}</Button>
            <Button disabled={busy} onclick={() => void saveTiers()} data-testid="commission-tiers-save">{g.tiersSave}</Button>
          </div>
        </section>
      {/if}
    </div>
  </SheetContent>
</Sheet>
