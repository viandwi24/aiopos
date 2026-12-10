<script lang="ts">
// Harga: a matrix of variants (rows) by type (columns). A cell saves when it loses focus; empty clears the price.
import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import DownloadSimpleIcon from "phosphor-svelte/lib/DownloadSimple";
import { onMount } from "svelte";
import { messages } from "#lib";
import { saveBlob } from "../customers/import.js";
import {
  type PriceMatrixItem,
  type PriceType,
  type PriceTypesApi,
  parseRupiah,
  priceTypesProblemText,
} from "./api.js";
import ImportBox from "./import-box.svelte";

let {
  api,
  canManage,
  onproblem,
}: { api: PriceTypesApi; canManage: boolean; onproblem: (p: unknown) => void } = $props();
const s = messages.pricetypes.prices;

let types = $state<PriceType[]>([]);
let items = $state<PriceMatrixItem[]>([]);
let hasMore = $state(false);
let loading = $state(true);
let query = $state("");
let cellError = $state<string | null>(null);

onMount(() => void load(true));

async function load(reset: boolean) {
  loading = true;
  const result = await api.matrix(query, reset ? 0 : items.length);
  loading = false;
  if (!result.ok) {
    onproblem(result.problem);
    return;
  }
  types = result.data.types;
  items = reset ? result.data.items : [...items, ...result.data.items];
  hasMore = result.data.has_more;
}

const priceOf = (it: PriceMatrixItem, typeId: string) =>
  it.prices.find((p) => p.type_id === typeId)?.price ?? null;

async function save(it: PriceMatrixItem, typeId: string, text: string) {
  const before = priceOf(it, typeId);
  const t = text.trim();
  const next = t === "" ? null : parseRupiah(t);
  if (t !== "" && next === null) {
    cellError = s.invalid;
    return;
  }
  cellError = null;
  if (next === before) return;
  const result = await api.setPrice(typeId, it.variant_id, next);
  if (!result.ok) {
    cellError = priceTypesProblemText(result.problem);
    return;
  }
  it.prices = [
    ...it.prices.filter((p) => p.type_id !== typeId),
    ...(next === null ? [] : [{ type_id: typeId, price: next }]),
  ];
  toast.success(s.saved);
}

async function download(format: "xlsx" | "csv") {
  const answer = await api.exportPrices(format);
  if (!answer.ok) {
    toast.error(s.downloadFailed);
    return;
  }
  saveBlob(answer.data, `harga-per-tipe.${format}`);
}
</script>

<div class="grid gap-[14px]" data-testid="pricetypes-prices">
  <p class="max-w-xl text-[14px] text-foreground-2">{s.lead}</p>
  <div class="flex flex-wrap items-center gap-2">
    <form class="max-w-sm grow" onsubmit={(e) => { e.preventDefault(); void load(true); }}>
      <Input type="search" bind:value={query} placeholder={s.search} aria-label={s.search} data-testid="price-search" />
    </form>
    <Button variant="outline" size="sm" onclick={() => download("xlsx")}><DownloadSimpleIcon aria-hidden="true" />{s.download}</Button>
    <Button variant="outline" size="sm" onclick={() => download("csv")}><DownloadSimpleIcon aria-hidden="true" />{s.downloadCsv}</Button>
  </div>
  {#if cellError}<p class="text-[13px] text-destructive" role="alert">{cellError}</p>{/if}
  {#if loading && items.length === 0}
    <div class="grid gap-2"><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
  {:else if types.length === 0}
    <p class="text-[14px] text-muted-foreground" data-testid="prices-no-types">{s.noTypes}</p>
  {:else if items.length === 0}
    <p class="text-[14px] text-muted-foreground">{s.empty}</p>
  {:else}
    <Table data-testid="price-matrix">
      <TableHeader>
        <TableRow>
          <TableHead>{s.product}</TableHead><TableHead class="text-end">{s.normal}</TableHead>
          {#each types as t (t.id)}<TableHead>{t.name}</TableHead>{/each}
        </TableRow>
      </TableHeader>
      <TableBody>
        {#each items as it (it.variant_id)}
          <TableRow>
            <TableCell class="font-medium">{it.product_name}{it.variant_name ? ` · ${it.variant_name}` : ""}</TableCell>
            <TableCell class="num text-end">{formatIDR(it.base_price)}</TableCell>
            {#each types as t (t.id)}
              <TableCell>
                <Input
                  class="num h-8 w-28"
                  inputmode="numeric"
                  value={priceOf(it, t.id)?.toString() ?? ""}
                  disabled={!canManage}
                  aria-label="{t.name} {it.product_name}"
                  onchange={(e) => save(it, t.id, e.currentTarget.value)}
                />
              </TableCell>
            {/each}
          </TableRow>
        {/each}
      </TableBody>
    </Table>
    {#if hasMore}<div><Button variant="outline" onclick={() => load(false)} disabled={loading}>{s.more}</Button></div>{/if}
  {/if}
  {#if canManage}
    <ImportBox
      title={messages.pricetypes.import.title}
      lead={messages.pricetypes.import.leadPrices}
      run={(f, dry, key) => api.importPrices(f, dry, key)}
      ondone={() => load(true)}
      testid="price-import"
    />
  {/if}
</div>
