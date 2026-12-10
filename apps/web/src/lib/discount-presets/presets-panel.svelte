<script lang="ts">
// "Diskon" tab of the settings (PAR-02): ready-made discounts the cashier picks in the discount dialog. Order (up
// and down), on and off, add, edit and archive; each change is saved at once. A preset only pre-fills a normal
// discount on the tablet, so nothing here changes how an amount is computed.
import { Field, formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@pos/ui/ui/dialog";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import ArrowDownIcon from "phosphor-svelte/lib/ArrowDown";
import ArrowUpIcon from "phosphor-svelte/lib/ArrowUp";
import PencilSimpleIcon from "phosphor-svelte/lib/PencilSimple";
import PlusIcon from "phosphor-svelte/lib/Plus";
import { onMount } from "svelte";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import Panel from "../ui/panel.svelte";
import Select from "../ui/select.svelte";
import type { DiscountPresetsApi } from "./api.js";
import {
  applyOrder,
  type DiscountKind,
  type DiscountPreset,
  type DiscountScope,
  KINDS,
  MAX_NAME,
  MAX_PRESETS,
  moveId,
  nameProblem,
  ordered,
  parseValue,
  presetProblemText,
  SCOPES,
  valueInput,
  valueText,
} from "./rules.js";

let { api }: { api: DiscountPresetsApi } = $props();

const m = messages.discountPresets;
const c = messages.common;

let presets = $state<DiscountPreset[] | null>(null);
let loadError = $state<string | null>(null);
let busy = $state<string | null>(null);

// The add/edit form: `editing` is the preset being changed, null for a new one.
let formOpen = $state(false);
let editing = $state<DiscountPreset | null>(null);
let name = $state("");
let kind = $state<DiscountKind>("percent");
let valueText_ = $state("");
let scope = $state<DiscountScope>("both");
let nameError = $state<string | null>(null);
let valueError = $state<string | null>(null);
let saving = $state(false);
let archiving = $state<DiscountPreset | null>(null);

const list = $derived(presets ? ordered(presets) : []);

async function load() {
  loadError = null;
  const result = await api.list();
  if (!result.ok) {
    loadError = presetProblemText(result.problem);
    return;
  }
  presets = result.data;
}

onMount(() => void load());

function openForm(preset: DiscountPreset | null) {
  editing = preset;
  name = preset?.name ?? "";
  kind = preset?.kind ?? "percent";
  valueText_ = preset ? valueInput(preset.kind, preset.value) : "";
  scope = preset?.scope ?? "both";
  nameError = null;
  valueError = null;
  formOpen = true;
}

async function save(event: SubmitEvent) {
  event.preventDefault();
  if (!presets || saving) return;
  nameError = nameProblem(name, presets, editing?.id);
  const value = parseValue(kind, valueText_);
  valueError = value === null ? (kind === "percent" ? m.form.percentInvalid : m.form.amountInvalid) : null;
  if (nameError || value === null) return;
  saving = true;
  const input = { name: name.trim(), kind, value, scope };
  const result = editing ? await api.update(editing.id, input) : await api.create(input);
  saving = false;
  if (!result.ok) {
    nameError = presetProblemText(result.problem);
    return;
  }
  const saved = result.data;
  presets = editing ? presets.map((x) => (x.id === saved.id ? saved : x)) : [...presets, saved];
  formOpen = false;
  toast.success(fill(editing ? m.form.updated : m.form.created, { name: saved.name }));
}

async function toggle(preset: DiscountPreset, input: HTMLInputElement) {
  const enabled = input.checked;
  if (!presets || busy) {
    input.checked = !enabled;
    return;
  }
  busy = preset.id;
  const result = await api.update(preset.id, { enabled });
  busy = null;
  if (!result.ok) {
    toast.error(presetProblemText(result.problem));
    // The switch already moved in the browser: put it back to what the server keeps.
    input.checked = !enabled;
    return;
  }
  presets = presets.map((x) => (x.id === preset.id ? result.data : x));
  toast.success(fill(enabled ? m.enabledOn : m.enabledOff, { name: preset.name }));
}

async function shift(preset: DiscountPreset, delta: -1 | 1) {
  if (!presets || busy) return;
  const before = presets;
  const ids = moveId(before, preset.id, delta);
  presets = applyOrder(before, ids);
  busy = preset.id;
  const result = await api.reorder(ids);
  busy = null;
  if (!result.ok) {
    presets = before;
    toast.error(presetProblemText(result.problem));
    return;
  }
  presets = result.data;
}

async function archive() {
  const target = archiving;
  if (!target || !presets || busy) return;
  busy = target.id;
  const result = await api.archive(target.id);
  busy = null;
  archiving = null;
  if (!result.ok) {
    toast.error(presetProblemText(result.problem));
    return;
  }
  presets = presets.filter((x) => x.id !== target.id);
  toast.success(fill(m.archiveConfirm.done, { name: target.name }));
}
</script>

<Panel title={m.title} description={m.lead} testid="discount-presets">
  {#snippet action()}
    <Button size="sm" onclick={() => openForm(null)} disabled={!presets || presets.length >= MAX_PRESETS} data-testid="add-preset"><PlusIcon aria-hidden="true" />{m.add}</Button>
  {/snippet}

  {#if loadError}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {loadError}
        <Button size="sm" variant="outline" onclick={load}>{c.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else if presets === null}
    <div class="grid gap-2" role="status" aria-label={m.loading}><Skeleton class="h-11 w-full" /><Skeleton class="h-11 w-full" /></div>
  {:else if list.length === 0}
    <p class="text-[14px] text-muted-foreground" data-testid="presets-empty">{m.empty}</p>
  {:else}
    <ol class="divide-y divide-border-2 rounded-lg border border-border">
      {#each list as preset, i (preset.id)}
        <li class="flex flex-wrap items-center gap-3 px-3 py-2.5" data-testid="preset-row">
          <span class="num w-5 text-[13px] text-muted-foreground">{i + 1}</span>
          <div class="grid min-w-0 flex-1 gap-0.5">
            <span class="text-[14px] font-medium {preset.enabled ? '' : 'text-muted-foreground'}">{preset.name}</span>
            <span class="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
              <Badge variant="secondary">{m.kinds[preset.kind]}</Badge>
              <span class="num">{valueText(preset, formatIDR)}</span>
              <span>{m.scopes[preset.scope]}</span>
            </span>
          </div>
          <label class="flex items-center gap-2 text-[13px]">
            <span class="sr-only">{preset.name}:</span>{m.enabled}
            <span class="relative inline-flex shrink-0">
              <input
                type="checkbox"
                role="switch"
                class="peer h-5 w-9 cursor-pointer appearance-none rounded-full bg-input transition-colors checked:bg-primary focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:cursor-not-allowed disabled:opacity-50"
                checked={preset.enabled}
                disabled={busy !== null}
                onchange={(e) => toggle(preset, e.currentTarget)}
                data-testid={`toggle-${preset.id}`}
              />
              <span class="pointer-events-none absolute top-0.5 left-0.5 size-4 rounded-full bg-white shadow-selected transition-transform peer-checked:translate-x-4" aria-hidden="true"></span>
            </span>
          </label>
          <div class="flex gap-1">
            <Button size="icon-sm" variant="outline" disabled={busy !== null || i === 0} aria-label={fill(m.up, { name: preset.name })} onclick={() => shift(preset, -1)}><ArrowUpIcon aria-hidden="true" /></Button>
            <Button size="icon-sm" variant="outline" disabled={busy !== null || i === list.length - 1} aria-label={fill(m.down, { name: preset.name })} onclick={() => shift(preset, 1)}><ArrowDownIcon aria-hidden="true" /></Button>
            <Button size="icon-sm" variant="outline" disabled={busy !== null} aria-label={`${m.edit} ${preset.name}`} onclick={() => openForm(preset)} data-testid={`edit-${preset.id}`}><PencilSimpleIcon aria-hidden="true" /></Button>
            <Button size="sm" variant="ghost" class="text-destructive-text" disabled={busy !== null} onclick={() => (archiving = preset)} data-testid={`archive-${preset.id}`}>{m.archive}</Button>
          </div>
        </li>
      {/each}
    </ol>
    <p class="text-[13px] text-muted-foreground">{fill(m.limitNote, { max: MAX_PRESETS })}</p>
  {/if}
</Panel>

<Dialog bind:open={formOpen}>
  <DialogContent>
    <form class="grid gap-4" onsubmit={save} novalidate>
      <DialogHeader>
        <DialogTitle>{editing ? m.form.editTitle : m.form.addTitle}</DialogTitle>
        <DialogDescription>{m.form.lead}</DialogDescription>
      </DialogHeader>
      <Field label={m.form.name} required placeholder={m.form.placeholder} maxlength={MAX_NAME} autocomplete="off" bind:value={name} error={nameError ?? undefined} data-testid="preset-name" />
      <Select label={m.form.kind} bind:value={kind} data-testid="preset-kind">
        {#each KINDS as k (k)}<option value={k}>{m.kinds[k]}</option>{/each}
      </Select>
      <Field
        label={kind === "percent" ? m.form.percent : m.form.amount}
        hint={kind === "percent" ? m.form.percentHint : m.form.amountHint}
        required
        inputmode="decimal"
        autocomplete="off"
        class="[&_input]:font-mono"
        bind:value={valueText_}
        error={valueError ?? undefined}
        data-testid="preset-value"
      />
      <Select label={m.form.scope} bind:value={scope} data-testid="preset-scope">
        {#each SCOPES as s (s)}<option value={s}>{m.scopes[s]}</option>{/each}
      </Select>
      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => (formOpen = false)}>{m.form.cancel}</Button>
        <Button type="submit" disabled={saving} data-testid="preset-save">{saving ? m.form.saving : m.form.save}</Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>

<Dialog open={archiving !== null} onOpenChange={(o) => !o && (archiving = null)}>
  <DialogContent>
    <DialogHeader>
      <DialogTitle>{fill(m.archiveConfirm.title, { name: archiving?.name ?? "" })}</DialogTitle>
      <DialogDescription>{m.archiveConfirm.body}</DialogDescription>
    </DialogHeader>
    <DialogFooter>
      <Button variant="outline" onclick={() => (archiving = null)}>{m.archiveConfirm.cancel}</Button>
      <Button variant="destructive" disabled={busy !== null} onclick={archive} data-testid="preset-archive-confirm">{m.archiveConfirm.confirm}</Button>
    </DialogFooter>
  </DialogContent>
</Dialog>
