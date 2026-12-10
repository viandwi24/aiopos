<script lang="ts">
// Add or edit one kitchen station. Only a name is needed: categories, printer and the late limit have defaults.
// The id is made when the sheet opens and is the Idempotency-Key; after a refusal the server keeps, the next try gets a new id.
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { refusalKept } from "../api/result.js";
import type { Category } from "../catalog/summary.js";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import SwitchRow from "../ui/switch-row.svelte";
import { type KitchenApi, kitchenProblemText, type Station } from "./api.js";

type Props = {
  open: boolean;
  station: Station | null;
  categories: Category[];
  api: KitchenApi;
  onsaved: () => void;
};
let { open = $bindable(), station, categories, api, onsaved }: Props = $props();

const s = messages.kitchen.sheet;

let name = $state("");
let printer = $state("");
let autoPrint = $state(false);
let late = $state("15");
let picked = $state<string[]>([]);
let errors = $state<Record<string, string>>({});
let formError = $state<string | null>(null);
let busy = $state(false);
let id = $state(uuidv7());

$effect(() => {
  if (!open) return;
  name = station?.name ?? "";
  printer = station?.printer_name ?? "";
  autoPrint = station?.auto_print ?? false;
  late = String(station?.late_after_min ?? 15);
  picked = [...(station?.category_ids ?? [])];
  errors = {};
  formError = null;
  id = uuidv7();
});

function toggle(categoryId: string) {
  picked = picked.includes(categoryId) ? picked.filter((c) => c !== categoryId) : [...picked, categoryId];
}

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  formError = null;
  const bad: Record<string, string> = {};
  const trimmed = name.trim();
  if (trimmed === "" || [...trimmed].length > 40) bad.name = s.invalidName;
  const minutes = Number(late.trim());
  if (!Number.isInteger(minutes) || minutes < 1 || minutes > 240) bad.late = s.invalidLate;
  errors = bad;
  if (Object.keys(bad).length > 0) return;
  busy = true;
  const fields = {
    name: trimmed,
    printer_name: printer.trim(),
    auto_print: autoPrint,
    late_after_min: minutes,
    category_ids: picked,
  };
  const result = station
    ? await api.updateStation(station.id, fields)
    : await api.createStation({ id, ...fields });
  busy = false;
  if (!result.ok) {
    formError = kitchenProblemText(result.problem);
    if (refusalKept(result.problem)) id = uuidv7();
    return;
  }
  toast.success(fill(s.saved, { name: trimmed }));
  open = false;
  onsaved();
}
</script>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader><SheetTitle>{station ? s.editTitle : s.addTitle}</SheetTitle></SheetHeader>
    <form class="grid content-start gap-4 px-[22px] pb-[22px]" onsubmit={submit} novalidate data-testid="station-form">
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}
      <Field label={s.name} placeholder={s.namePlaceholder} error={errors.name} maxlength={40} autocomplete="off" bind:value={name} data-testid="station-name" />
      <fieldset class="grid gap-1.5">
        <legend class="text-[13px] font-medium">{s.categories}</legend>
        {#if categories.length === 0}
          <p class="text-[13px] text-muted-foreground">{s.noCategories}</p>
        {:else}
          <div class="flex flex-wrap gap-2">
            {#each categories as c (c.id)}
              <label class="flex min-h-9 cursor-pointer items-center gap-2 rounded-md border border-border px-3 text-[14px] has-[:checked]:border-primary has-[:checked]:bg-primary-soft">
                <input type="checkbox" class="size-4" checked={picked.includes(c.id)} onchange={() => toggle(c.id)} data-testid={`station-cat-${c.id}`} />
                {c.name}
              </label>
            {/each}
          </div>
        {/if}
        <p class="text-xs text-muted-foreground">{s.categoriesHint}</p>
      </fieldset>
      <Field label={s.printer} placeholder={s.printerPlaceholder} hint={s.printerHint} maxlength={60} autocomplete="off" bind:value={printer} data-testid="station-printer" />
      <SwitchRow label={s.autoPrint} hint={s.autoPrintHint} bind:checked={autoPrint} testid="station-autoprint" />
      <Field label={s.late} hint={s.lateHint} error={errors.late} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={late} data-testid="station-late" />
      <div class="flex justify-end gap-2">
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={busy} data-testid="station-submit">{busy ? messages.common.saving : s.save}</Button>
      </div>
    </form>
  </SheetContent>
</Sheet>
