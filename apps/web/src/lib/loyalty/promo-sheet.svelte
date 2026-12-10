<script lang="ts">
// Add or edit one promo. A name and a reward are enough: every day, all day, no minimum is the default, so the
// simplest promo is two fields. Schedule and conditions sit below for those who want them.
import { Field, SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import Select from "../ui/select.svelte";
import { type LoyaltyApi, loyaltyProblemText, type Promo } from "./api.js";
import {
  ALL_DAYS,
  bpToPercent,
  formatTime,
  hasDay,
  parseScaled,
  parseTime,
  parseWhole,
  toggleDay,
} from "./pure.js";

type Option = { id: string; name: string };
type Props = {
  open: boolean;
  promo: Promo | null;
  api: LoyaltyApi;
  categories: Option[];
  products: Option[];
  onsaved: () => void;
};
let { open = $bindable(), promo, api, categories, products, onsaved }: Props = $props();
const s = messages.loyalty.promos;

let name = $state("");
let days = $state(ALL_DAYS);
let from = $state("");
let to = $state("");
let startsOn = $state("");
let endsOn = $state("");
let minSubtotal = $state("");
let membersOnly = $state(false);
let scope = $state<"order" | "items">("order");
let categoryId = $state("");
let productId = $state("");
let kind = $state<"percent" | "amount">("percent");
let value = $state("");
let errors = $state<Record<string, string>>({});
let formError = $state<string | null>(null);
let busy = $state(false);
let shownFor = $state<string | null>(null);

$effect(() => {
  if (!open) {
    shownFor = null;
    return;
  }
  const key = promo?.id ?? "new";
  if (shownFor === key) return;
  shownFor = key;
  name = promo?.name ?? "";
  days = promo?.days_mask ?? ALL_DAYS;
  from = formatTime(promo?.start_minute ?? null);
  to = formatTime(promo?.end_minute ?? null);
  startsOn = promo?.starts_on ?? "";
  endsOn = promo?.ends_on ?? "";
  minSubtotal = promo && promo.min_subtotal > 0 ? String(promo.min_subtotal) : "";
  membersOnly = promo?.members_only ?? false;
  scope = promo?.scope ?? "order";
  categoryId = promo?.category_id ?? "";
  productId = promo?.product_id ?? "";
  kind = promo?.reward_kind ?? "percent";
  value = promo
    ? promo.reward_kind === "percent"
      ? bpToPercent(promo.reward_value)
      : String(promo.reward_value)
    : "";
  errors = {};
  formError = null;
});

const kindOptions = [
  { value: "percent" as const, label: s.percent },
  { value: "amount" as const, label: s.amount },
];
const scopeOptions = [
  { value: "order" as const, label: s.scopeOrder },
  { value: "items" as const, label: s.scopeItems },
];

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  formError = null;
  const bad: Record<string, string> = {};
  const trimmed = name.trim();
  if (trimmed === "" || [...trimmed].length > 80) bad.name = s.invalidName;
  if (days === 0) bad.days = s.noDays;
  const start = from.trim() === "" ? null : parseTime(from);
  const end = to.trim() === "" ? null : parseTime(to);
  if ((from.trim() !== "" && start === null) || (to.trim() !== "" && end === null)) bad.hours = s.invalidTime;
  else if ((start === null) !== (end === null) || (start !== null && end !== null && start >= end))
    bad.hours = s.invalidTime;
  if (startsOn && endsOn && endsOn < startsOn) bad.dates = s.invalidDates;
  const minSub = minSubtotal.trim() === "" ? 0 : parseWhole(minSubtotal);
  if (minSub === null) bad.minSubtotal = s.invalidNumber;
  let reward: number | null;
  if (kind === "percent") {
    reward = parseScaled(value, 2);
    if (reward === null || reward < 1 || reward > 10000) bad.value = s.invalidPercent;
  } else {
    reward = parseWhole(value);
    if (reward === null || reward < 1) bad.value = s.invalidNumber;
  }
  errors = bad;
  if (Object.keys(bad).length > 0 || reward === null || minSub === null) return;
  busy = true;
  const body = {
    name: trimmed,
    active: promo?.active ?? true,
    starts_on: startsOn || null,
    ends_on: endsOn || null,
    days_mask: days,
    start_minute: start,
    end_minute: end,
    min_subtotal: minSub,
    members_only: membersOnly,
    scope,
    category_id: scope === "items" && categoryId ? categoryId : null,
    product_id: scope === "items" && productId ? productId : null,
    reward_kind: kind,
    reward_value: reward,
  };
  const result = promo ? await api.updatePromo(promo.id, body) : await api.createPromo(uuidv7(), body);
  busy = false;
  if (!result.ok) {
    formError = loyaltyProblemText(result.problem);
    return;
  }
  toast.success(fill(s.saved, { name: trimmed }));
  open = false;
  onsaved();
}
</script>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader><SheetTitle>{promo ? s.editTitle : s.addTitle}</SheetTitle></SheetHeader>
    <form class="grid content-start gap-4 px-[22px] pb-[22px]" onsubmit={submit} novalidate data-testid="promo-form">
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}
      <Field label={s.name} placeholder={s.namePlaceholder} error={errors.name} maxlength={80} autocomplete="off" bind:value={name} data-testid="promo-name" />

      <div class="grid gap-1.5">
        <span class="text-[13px] font-medium">{s.kind}</span>
        <SegmentedControl size="compact" label={s.kind} options={kindOptions} value={kind} onchange={(v: "percent" | "amount") => (kind = v)} testid="promo-kind" />
      </div>
      <Field label={kind === "percent" ? s.percentValue : s.amountValue} error={errors.value} inputmode="decimal" autocomplete="off" class="[&_input]:font-mono" bind:value={value} data-testid="promo-value" />

      <div class="grid gap-1.5">
        <span class="text-[13px] font-medium">{s.scope}</span>
        <SegmentedControl size="compact" label={s.scope} options={scopeOptions} value={scope} onchange={(v: "order" | "items") => (scope = v)} testid="promo-scope" />
      </div>
      {#if scope === "items"}
        <p class="-mt-2 text-xs text-muted-foreground">{s.scopeItemsHint}</p>
        <Select label={s.category} bind:value={categoryId} data-testid="promo-category">
          <option value="">{s.anyCategory}</option>
          {#each categories as c (c.id)}<option value={c.id}>{c.name}</option>{/each}
        </Select>
        <Select label={s.product} bind:value={productId} data-testid="promo-product">
          <option value="">{s.anyProduct}</option>
          {#each products as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
        </Select>
      {/if}

      <fieldset class="grid gap-2">
        <legend class="mb-1 text-[13px] font-medium">{s.days}</legend>
        <div class="flex flex-wrap gap-1.5" data-testid="promo-days">
          {#each s.dayNames as label, i (i)}
            <button
              type="button"
              aria-pressed={hasDay(days, i)}
              class="h-9 min-w-11 rounded-md border px-2 text-[13px] font-medium focus-visible:outline-2 focus-visible:outline-ring {hasDay(days, i) ? 'border-primary bg-primary text-primary-foreground' : 'border-input bg-card text-foreground-2'}"
              onclick={() => (days = toggleDay(days, i))}
            >{label}</button>
          {/each}
        </div>
        {#if errors.days}<p class="text-xs text-destructive-text" role="alert">{errors.days}</p>{/if}
      </fieldset>

      <div class="grid gap-1.5">
        <span class="text-[13px] font-medium">{s.hours}</span>
        <div class="grid grid-cols-2 gap-3">
          <Field label={s.from} placeholder="17:00" inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={from} data-testid="promo-from" />
          <Field label={s.to} placeholder="21:00" inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={to} data-testid="promo-to" />
        </div>
        <p class="text-xs {errors.hours ? 'text-destructive-text' : 'text-muted-foreground'}" role={errors.hours ? "alert" : undefined}>{errors.hours ?? s.hoursHint}</p>
      </div>

      <div class="grid gap-1.5">
        <span class="text-[13px] font-medium">{s.dates}</span>
        <div class="grid grid-cols-2 gap-3">
          <Field label={s.startsOn} type="date" bind:value={startsOn} data-testid="promo-starts" />
          <Field label={s.endsOn} type="date" bind:value={endsOn} data-testid="promo-ends" />
        </div>
        <p class="text-xs {errors.dates ? 'text-destructive-text' : 'text-muted-foreground'}" role={errors.dates ? "alert" : undefined}>{errors.dates ?? s.datesHint}</p>
      </div>

      <Field label={s.minSubtotal} error={errors.minSubtotal} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={minSubtotal} data-testid="promo-min" />
      <label class="flex items-center gap-2 text-[14px]"><input type="checkbox" bind:checked={membersOnly} data-testid="promo-members" />{s.membersOnly}</label>

      <div class="flex justify-end gap-2">
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={busy} data-testid="promo-submit">{busy ? messages.common.saving : s.save}</Button>
      </div>
    </form>
  </SheetContent>
</Sheet>
