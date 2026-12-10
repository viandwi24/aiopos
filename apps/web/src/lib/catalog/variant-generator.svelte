<script lang="ts">
// "Buat dari dua atribut" (PAR-15): two lists of values become one variant per pair, added to the sheet's rows as new
// rows. Nothing is saved here: the sheet's Save creates them with the same calls as a variant added by hand.
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { messages } from "#lib";
import { newRow, type Row } from "./product-form.js";
import { fill } from "./text.js";
import { combine, generate, splitValues } from "./variant-generator.js";

type Props = {
  /** The rows the sheet has now, so names and SKUs already in use are not repeated. */
  rows: Row[];
  onadd: (rows: Row[]) => void;
};

let { rows, onadd }: Props = $props();

const g = messages.labels.generator;
let open = $state(false);
let first = $state("");
let second = $state("");
let price = $state("");
let cost = $state("");
let skuStem = $state("");
let problem = $state<string | null>(null);

const count = $derived(combine(splitValues(first), splitValues(second)).length);

function submit() {
  const result = generate(
    { first, second, price, cost, skuStem },
    rows.map((r) => r.name),
    rows.map((r) => r.sku).filter((s) => s.trim() !== ""),
  );
  if (!result.ok) {
    problem = g.problems[result.problem];
    return;
  }
  problem = null;
  onadd(
    result.variants.map((v) => {
      const row = newRow(crypto.randomUUID(), v.name);
      row.price = String(v.price);
      row.cost = v.cost === null ? "" : String(v.cost);
      row.sku = v.sku;
      return row;
    }),
  );
  first = second = price = cost = skuStem = "";
  open = false;
}
</script>

{#if !open}
  <Button type="button" variant="outline" size="sm" class="justify-self-start" onclick={() => (open = true)} data-testid="open-generator">
    {g.open}
  </Button>
{:else}
  <div class="grid gap-3 rounded-lg border border-border p-3" data-testid="variant-generator">
    <h3 class="text-[13px] font-medium">{g.title}</h3>
    <p class="text-xs text-muted-foreground">{g.description}</p>
    {#if problem}
      <Alert variant="destructive" role="alert"><AlertDescription>{problem}</AlertDescription></Alert>
    {/if}
    <Field label={g.first} placeholder={g.firstHint} autocomplete="off" bind:value={first} />
    <Field label={g.second} placeholder={g.secondHint} autocomplete="off" bind:value={second} />
    <Field label={g.price} required inputmode="numeric" autocomplete="off" bind:value={price} />
    <Field label={g.cost} inputmode="numeric" autocomplete="off" bind:value={cost} />
    <Field label={g.skuStem} hint={g.skuStemHint} autocomplete="off" bind:value={skuStem} />
    {#if count > 0}<p class="text-xs" role="status">{fill(g.preview, { n: count })}</p>{/if}
    <div class="flex items-center gap-2">
      <Button type="button" size="sm" onclick={submit} data-testid="generator-add">{g.createRows}</Button>
      <Button type="button" size="sm" variant="ghost" onclick={() => (open = false)}>{g.cancel}</Button>
    </div>
  </div>
{/if}
