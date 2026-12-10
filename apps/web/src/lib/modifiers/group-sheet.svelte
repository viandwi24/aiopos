<script lang="ts">
// Create or change one option group with its options (CORE-09). New options are sent first, then the group's
// bounds, then changes to saved options, so a higher minimum always has its options and a lower one lets an
// archive through. Ids are made here and kept for retries; a refusal the server keeps gets a new id.
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import ArrowDownIcon from "phosphor-svelte/lib/ArrowDown";
import ArrowUpIcon from "phosphor-svelte/lib/ArrowUp";
import PlusIcon from "phosphor-svelte/lib/Plus";
import XIcon from "phosphor-svelte/lib/X";
import { untrack } from "svelte";
import { messages } from "#lib";
import { refusalKept } from "../api/result.js";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import type { ModifiersApi } from "./api.js";
import { modifierProblemText } from "./errors.js";
import {
  createBody,
  type DraftErrors,
  draftOf,
  editPlan,
  emptyDraft,
  type GroupDraft,
  hasErrors,
  MAX_OPTIONS,
  type ModifierGroup,
  move,
  newOptionRow,
  type OptionRow,
  planIsEmpty,
  validate,
} from "./form.js";

let {
  open = $bindable(false),
  group,
  api,
  onsaved,
}: {
  open?: boolean;
  group: ModifierGroup | null;
  api: ModifiersApi;
  onsaved: (group: ModifierGroup) => void;
} = $props();

const m = messages.modifiers;
const f = m.form;
const c = messages.common;

let draft = $state<GroupDraft>(emptyDraft(uuidv7));
let errors = $state<DraftErrors>({ rows: {} });
let formError = $state<string | null>(null);
let saving = $state(false);
let groupId = uuidv7();
// Option ids per row key, renewed after a refusal the server keeps under that key.
let optionIds: Record<string, string> = {};

function reset() {
  draft = group ? draftOf(group) : emptyDraft(uuidv7);
  errors = { rows: {} };
  formError = null;
  saving = false;
  groupId = uuidv7();
  optionIds = {};
}

$effect(() => {
  if (open) untrack(reset);
});

const optionId = (row: OptionRow) => optionIds[row.key] ?? row.key;

function addRow() {
  if (draft.options.length >= MAX_OPTIONS) return;
  draft.options.push(newOptionRow(uuidv7()));
}

function moveRow(index: number, delta: number) {
  draft.options = move(draft.options, index, delta);
}

function dropRow(key: string) {
  draft.options = draft.options.filter((o) => o.key !== key);
}

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (saving) return;
  formError = null;
  errors = validate(draft);
  if (hasErrors(errors)) return;
  saving = true;
  try {
    if (!group) {
      const result = await api.create(createBody(groupId, draft, optionId));
      if (!result.ok) {
        if (refusalKept(result.problem)) groupId = uuidv7();
        formError = modifierProblemText(result.problem);
        return;
      }
      finish(result.data);
      return;
    }
    const plan = editPlan(group, draft, optionId);
    if (planIsEmpty(plan)) {
      open = false;
      return;
    }
    let latest: ModifierGroup = group;
    let changed = false;
    const fail = (problem: Parameters<typeof modifierProblemText>[0]) => {
      formError = changed ? `${modifierProblemText(problem)} ${f.partial}` : modifierProblemText(problem);
      if (changed) onsaved(latest);
    };
    for (const option of plan.add) {
      const result = await api.addOption(group.id, option);
      if (!result.ok) {
        const row = draft.options.find((o) => optionId(o) === option.id);
        if (row && refusalKept(result.problem)) optionIds[row.key] = uuidv7();
        return fail(result.problem);
      }
      latest = result.data;
      changed = true;
      // The row is saved now: later steps (and a retry) treat it as a saved option.
      const row = draft.options.find((o) => optionId(o) === option.id);
      if (row) row.id = option.id;
    }
    if (Object.keys(plan.group).length > 0) {
      const result = await api.update(group.id, plan.group);
      if (!result.ok) return fail(result.problem);
      latest = result.data;
      changed = true;
    }
    for (const { id, patch } of plan.options) {
      const result = await api.updateOption(group.id, id, patch);
      if (!result.ok) return fail(result.problem);
      latest = result.data;
      changed = true;
    }
    finish(latest);
  } finally {
    saving = false;
  }
}

function finish(saved: ModifierGroup) {
  open = false;
  toast.success(f.saved);
  onsaved(saved);
}
</script>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-lg">
    <SheetHeader>
      <SheetTitle>{group ? fill(f.editTitle, { name: group.name }) : f.createTitle}</SheetTitle>
      <SheetDescription>{f.lead}</SheetDescription>
    </SheetHeader>

    <form class="grid content-start gap-4 px-[22px]" onsubmit={submit} novalidate>
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}

      <Field label={f.name} required placeholder={f.namePlaceholder} autocomplete="off" bind:value={draft.name} error={errors.name} />

      <div class="grid gap-3 sm:grid-cols-2">
        <Field label={f.min} inputmode="numeric" class="[&_input]:font-mono" hint={f.minHint} bind:value={draft.min} error={errors.min} data-testid="group-min" />
        <Field label={f.max} inputmode="numeric" class="[&_input]:font-mono" bind:value={draft.max} error={errors.max} data-testid="group-max" />
      </div>

      <fieldset class="grid gap-2">
        <legend class="mb-1 text-[13px] font-medium">{f.options}</legend>
        <div class="grid gap-2">
          {#each draft.options as row, i (row.key)}
            {@const rowErrors = errors.rows[row.key]}
            {@const label = row.name.trim() || f.newOption}
            <div class="grid gap-2 rounded-lg border border-border p-2.5 {row.archived ? 'bg-muted opacity-70' : ''}" data-testid="option-row">
              <div class="grid grid-cols-[1fr_120px] gap-2">
                <Field label={f.optionName} autocomplete="off" bind:value={row.name} error={rowErrors?.name} disabled={row.archived} />
                <Field label={f.optionPrice} inputmode="numeric" class="[&_input]:font-mono" bind:value={row.price} error={rowErrors?.price} disabled={row.archived} />
              </div>
              <div class="flex flex-wrap items-center justify-between gap-2">
                <div class="flex gap-1">
                  <Button type="button" size="icon-sm" variant="outline" disabled={i === 0} aria-label={fill(c.moveUp, { name: label })} onclick={() => moveRow(i, -1)}><ArrowUpIcon aria-hidden="true" /></Button>
                  <Button type="button" size="icon-sm" variant="outline" disabled={i === draft.options.length - 1} aria-label={fill(c.moveDown, { name: label })} onclick={() => moveRow(i, 1)}><ArrowDownIcon aria-hidden="true" /></Button>
                </div>
                {#if row.id === null}
                  <Button type="button" size="sm" variant="ghost" aria-label={fill(f.removeOption, { name: label })} onclick={() => dropRow(row.key)}><XIcon aria-hidden="true" />{c.cancel}</Button>
                {:else if row.archived}
                  <span class="flex items-center gap-2 text-[13px] text-muted-foreground">
                    {f.archivedOption}
                    <Button type="button" size="sm" variant="ghost" aria-label={fill(f.restoreOption, { name: label })} onclick={() => (row.archived = false)}>{m.actions.restore}</Button>
                  </span>
                {:else}
                  <Button type="button" size="sm" variant="ghost" aria-label={fill(f.archiveOption, { name: label })} onclick={() => (row.archived = true)}>{m.actions.archive}</Button>
                {/if}
              </div>
            </div>
          {/each}
        </div>
        {#if errors.options}<p class="text-xs text-destructive-text" role="alert">{errors.options}</p>{/if}
        <Button type="button" variant="outline" size="sm" class="justify-self-start" disabled={draft.options.length >= MAX_OPTIONS} onclick={addRow}>
          <PlusIcon aria-hidden="true" />{f.addOption}
        </Button>
        <p class="text-xs text-muted-foreground">{f.optionPriceHint}</p>
      </fieldset>

      <SheetFooter class="px-0 pb-[22px]">
        <Button type="button" variant="outline" onclick={() => (open = false)}>{f.cancel}</Button>
        <Button type="submit" disabled={saving} data-testid="save-group">{saving ? f.saving : f.save}</Button>
      </SheetFooter>
    </form>
  </SheetContent>
</Sheet>
