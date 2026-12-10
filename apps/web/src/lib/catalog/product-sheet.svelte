<script lang="ts">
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
import { untrack } from "svelte";
import { messages } from "#lib";
import { refusalKept } from "../api/result.js";
import { session } from "../api/session.svelte.js";
import type { FilesApi } from "../files/api.js";
import PhotoField from "../files/photo-field.svelte";
import { modulesStore } from "../platform/instance.js";
import { activeKeys } from "../platform/summary.js";
import ProductUnitsSection from "../units/product-units-section.svelte";
import type { CatalogApi } from "./api.js";
import { type ApiProblem, problemText } from "./errors.js";
import {
  createBody,
  emptyFields,
  type Fields,
  type FormErrors,
  fieldsOf,
  hasErrors,
  newRow,
  newVariantBody,
  productPatch,
  type Row,
  rowOf,
  validate,
  variantPatch,
} from "./product-form.js";
import type { Category, Product } from "./summary.js";
import { fill } from "./text.js";
import VariantGenerator from "./variant-generator.svelte";

type Props = {
  open: boolean;
  /** null = a new product. */
  product: Product | null;
  categories: Category[];
  api: CatalogApi;
  /** Photos of products (PAR-01). */
  files: FilesApi;
  onsaved: (product: Product) => void;
};

let { open = $bindable(), product, categories, api, files, onsaved }: Props = $props();

const m = messages.catalog;
const f = m.form;
const selectClass =
  "h-9 w-full rounded-md border border-input bg-card px-3 text-sm text-foreground outline-none focus-visible:border-ring focus-visible:shadow-ring";

let fields = $state<Fields>({ ...emptyFields });
let before = $state<Fields>({ ...emptyFields });
let rows = $state<Row[]>([newRow("main", f.defaultVariant)]);
let original = $state<Product | null>(null);
let etag = $state<string | null>(null);
let errors = $state<FormErrors>({ prices: {}, costs: {} });
let skuWarnings = $state<Record<string, string>>({});
let formError = $state<string | null>(null);
let loading = $state(false);
let saving = $state(false);
// One id per opening: a second tap on Save after a dropped connection repeats the same create, not a new product.
// A refusal that the server keeps under the key (a taken SKU, a bad value) ends that key: the fixed Save needs a new one.
let createId = $state(crypto.randomUUID());
// The same for a new variant row: its Idempotency-Key is the row's id until a kept refusal, then a new one.
let variantIds: Record<string, string> = {};
// Counts openings, so the read of an earlier opening that arrives late is dropped, not poured over this one.
let opening = 0;

const editing = $derived(product !== null);
// The "Satuan" section (PAR-06): only while the module is on and the member may manage the catalog.
const unitsOn = $derived(
  activeKeys(modulesStore.items).includes("retail.units") && session.can("catalog.manage"),
);
// A product with only its default variant shows price and SKU as plain fields (CORE-08 rule 2).
const single = $derived(rows.length === 1);

function load(next: Product, tag: string | null) {
  original = next;
  etag = tag;
  fields = fieldsOf(next);
  before = fieldsOf(next);
  rows = next.variants.map(rowOf);
}

function reset() {
  errors = { prices: {}, costs: {} };
  skuWarnings = {};
  formError = null;
  saving = false;
  createId = crypto.randomUUID();
  variantIds = {};
  if (product === null) {
    opening++;
    loading = false;
    original = null;
    etag = null;
    fields = { ...emptyFields };
    before = { ...emptyFields };
    rows = [newRow("main", f.defaultVariant)];
    return;
  }
  // The list has no ETag, so an edit starts from a fresh read.
  const id = product.id;
  const mine = ++opening;
  load(product, null);
  loading = true;
  void api.getProduct(id).then((result) => {
    if (mine !== opening) return;
    loading = false;
    if (!result.ok) {
      formError = problemText(result.problem);
      return;
    }
    load(result.data, result.etag);
  });
}

$effect(() => {
  if (open) untrack(reset);
});

async function checkSku(row: Row) {
  const sku = row.sku.trim();
  delete skuWarnings[row.key];
  const known = original?.variants.find((v) => v.id === row.id);
  if (sku === "" || known?.sku === sku) return;
  const result = await api.findBySku(sku);
  if (!result.ok || row.sku.trim() !== sku) return;
  const other = (result.data.items ?? []).find(
    (p) => p.id !== original?.id || p.variants.some((v) => v.sku === sku && v.id !== row.id),
  );
  if (!other) return;
  const owner = other.variants.find((v) => v.sku === sku);
  skuWarnings[row.key] = fill(f.skuTaken, {
    sku,
    name: other.name,
    archived: other.archived || owner?.archived ? f.skuTakenArchived : "",
  });
}

function variantId(row: Row): string {
  return variantIds[row.key] ?? row.key;
}

function addVariant() {
  rows.push(newRow(crypto.randomUUID()));
}

function addGenerated(generated: Row[]) {
  rows.push(...generated);
  toast.success(fill(messages.labels.generator.added, { n: generated.length }));
}

function removeNewRow(key: string) {
  rows = rows.filter((r) => r.key !== key);
}

function fail(problem: ApiProblem, rowKey?: string) {
  if (problem.code === "sku_taken" && rowKey) {
    skuWarnings[rowKey] = problemText(problem);
    return;
  }
  formError = problemText(problem);
}

async function create() {
  const body = createBody(createId, fields, rows[0]);
  const result = await api.createProduct(body);
  if (!result.ok) {
    if (refusalKept(result.problem)) createId = crypto.randomUUID();
    return fail(result.problem, rows[0].key);
  }
  // A photo chosen before the first save is attached right after the product exists.
  if (fields.imageFileId !== "") {
    const attached = await api.updateProduct(
      result.data.id,
      { image_file_id: fields.imageFileId },
      result.etag,
    );
    if (attached.ok) return done(attached.data);
    toast.error(problemText(attached.problem));
  }
  done(result.data);
}

async function update() {
  if (!original) return;
  const id = original.id;
  let current = original;
  let tag = etag;

  const patch = productPatch(before, fields);
  if (Object.keys(patch).length > 0) {
    const result = await api.updateProduct(id, patch, tag);
    if (!result.ok) return fail(result.problem);
    current = result.data;
    tag = result.etag ?? tag;
  }
  for (const row of rows) {
    const known = row.id === null ? undefined : original.variants.find((v) => v.id === row.id);
    if (known) {
      const change = variantPatch(known, row);
      if (Object.keys(change).length === 0) continue;
      const result = await api.updateVariant(id, known.id, change, tag);
      if (!result.ok) return failAfterPartial(result.problem, row.key);
      current = result.data;
      tag = result.etag ?? tag;
    } else {
      const result = await api.createVariant(id, newVariantBody(variantId(row), row));
      if (!result.ok) {
        if (refusalKept(result.problem)) variantIds[row.key] = crypto.randomUUID();
        return failAfterPartial(result.problem, row.key);
      }
      current = result.data;
      tag = result.etag ?? tag;
    }
  }
  done(current);
}

// An earlier step may already be saved. Show the server's state so the screen never lies about it.
async function failAfterPartial(problem: ApiProblem, rowKey: string) {
  fail(problem, rowKey);
  if (!original) return;
  const fresh = await api.getProduct(original.id);
  if (fresh.ok) {
    onsaved(fresh.data);
    // A new row that was already created has the server's variant with the same id, so skip it here.
    const keep = rows.filter((r) => r.id === null && !fresh.data.variants.some((v) => v.id === variantId(r)));
    const message = formError;
    load(fresh.data, fresh.etag);
    rows = [...rows, ...keep];
    formError = message;
  }
}

function done(saved: Product) {
  onsaved(saved);
  toast.success(f.saved);
  open = false;
}

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (saving) return;
  formError = null;
  errors = validate(fields, rows, {
    nameRequired: f.nameRequired,
    priceInvalid: f.priceInvalid,
    costInvalid: f.costInvalid,
  });
  if (hasErrors(errors)) return;
  saving = true;
  try {
    await (editing ? update() : create());
  } finally {
    saving = false;
  }
}
</script>

{#snippet variantFields(row: Row, compact: boolean)}
  <Field
    label={f.price}
    required
    inputmode="numeric"
    autocomplete="off"
    bind:value={row.price}
    hint={compact ? undefined : f.priceHint}
    error={errors.prices[row.key]}
  />
  <Field label={f.cost} inputmode="numeric" autocomplete="off" bind:value={row.cost} error={errors.costs[row.key]} />
  <Field
    label={f.sku}
    autocomplete="off"
    bind:value={row.sku}
    hint={skuWarnings[row.key] ? undefined : f.skuHint}
    error={skuWarnings[row.key]}
    onblur={() => checkSku(row)}
  />
  <Field label={f.barcode} autocomplete="off" inputmode="numeric" bind:value={row.barcode} />
{/snippet}

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader>
      <SheetTitle>{editing ? f.editTitle : f.createTitle}</SheetTitle>
      <SheetDescription>{f.description}</SheetDescription>
    </SheetHeader>

    <form class="grid content-start gap-4 px-[22px]" onsubmit={submit} novalidate>
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}

      <!-- Nothing can be typed or added until the server's copy has been read: it replaces the rows (#106). -->
      <fieldset class="contents" disabled={loading}>
      <Field label={f.name} required autocomplete="off" bind:value={fields.name} error={errors.name} disabled={loading} />

      <PhotoField api={files} bind:value={fields.imageFileId} saved={before.imageFileId} name={fields.name} disabled={loading} />

      {#if single}
        <Field
          label={f.price}
          required
          inputmode="numeric"
          autocomplete="off"
          bind:value={rows[0].price}
          hint={f.priceHint}
          error={errors.prices[rows[0].key]}
          disabled={loading}
        />
      {/if}

      <details class="grid gap-4" open={editing}>
        <summary class="cursor-pointer text-[13px] font-medium text-foreground-2">{f.more}</summary>
        <div class="mt-3 grid gap-4">
          <div class="grid gap-1.5">
            <label for="product-category" class="text-[13px] font-medium">{f.category}</label>
            <select id="product-category" class={selectClass} bind:value={fields.categoryId} disabled={loading}>
              <option value="">{m.noCategory}</option>
              {#each categories.filter((c) => !c.archived || c.id === fields.categoryId) as category (category.id)}
                <option value={category.id}>{category.name}</option>
              {/each}
            </select>
          </div>

          {#if single}
            <Field label={f.cost} inputmode="numeric" autocomplete="off" bind:value={rows[0].cost} error={errors.costs[rows[0].key]} />
            <Field
              label={f.sku}
              autocomplete="off"
              bind:value={rows[0].sku}
              hint={skuWarnings[rows[0].key] ? undefined : f.skuHint}
              error={skuWarnings[rows[0].key]}
              onblur={() => checkSku(rows[0])}
            />
            <Field label={f.barcode} autocomplete="off" inputmode="numeric" bind:value={rows[0].barcode} />
          {/if}

          <fieldset class="grid gap-2">
            <legend class="text-[13px] font-medium">{f.kind}</legend>
            <label class="flex items-center gap-2 text-sm"><input type="radio" value="item" bind:group={fields.kind} />{f.kindItem}</label>
            <label class="flex items-center gap-2 text-sm"><input type="radio" value="service" bind:group={fields.kind} />{f.kindService}</label>
          </fieldset>
          {#if fields.kind === "item"}
            <label class="flex items-center gap-2 text-sm"><input type="checkbox" bind:checked={fields.trackStock} />{f.trackStock}</label>
          {/if}
          <label class="flex items-center gap-2 text-sm"><input type="checkbox" bind:checked={fields.taxExempt} />{f.taxExempt}</label>
          <label class="flex items-center gap-2 text-sm"><input type="checkbox" bind:checked={fields.feeFlag} data-testid="fee-flag" />{f.feeFlag}</label>
          <p class="text-xs text-muted-foreground">{f.feeFlagHint}</p>
        </div>
      </details>

      {#if editing}
        <section class="grid gap-3" aria-label={f.variants}>
          {#if !single}
            <h3 class="text-[13px] font-medium">{f.variants}</h3>
            {#each rows as row (row.key)}
              <div class="grid gap-3 rounded-lg border border-border p-3" data-testid="variant-row">
                <Field label={f.variantName} required autocomplete="off" bind:value={row.name} />
                {@render variantFields(row, true)}
                <div class="flex items-center justify-between">
                  {#if row.id === null}
                    <Button type="button" variant="ghost" size="sm" onclick={() => removeNewRow(row.key)}>{m.actions.cancel}</Button>
                  {:else}
                    <label class="flex items-center gap-2 text-sm">
                      <input type="checkbox" bind:checked={row.archived} />{row.archived ? f.restoreVariant : f.archiveVariant}
                    </label>
                  {/if}
                </div>
              </div>
            {/each}
          {/if}
          {#if unitsOn}
            <ProductUnitsSection variants={rows.filter((r) => r.id !== null && !r.archived).map((r) => ({ id: r.id as string, name: r.name }))} />
          {/if}
          <Button type="button" variant="outline" size="sm" class="justify-self-start" onclick={addVariant}>{f.addVariant}</Button>
          <VariantGenerator {rows} onadd={addGenerated} />
          {#if single}<p class="text-xs text-muted-foreground">{messages.labels.generator.defaultHint}</p>{/if}
        </section>
      {/if}
      </fieldset>

      <SheetFooter class="px-0 pb-[22px]">
        <Button type="button" variant="outline" onclick={() => (open = false)}>{m.actions.cancel}</Button>
        <Button type="submit" disabled={saving || loading}>{saving ? m.actions.saving : m.actions.save}</Button>
      </SheetFooter>
    </form>
  </SheetContent>
</Sheet>
