<script lang="ts" generics="T">
// A report table (DESIGN 3.7): header buttons sort (hidden figures stay last), figures right-aligned in mono, a
// "Total" row from the server at the bottom. On a phone the table becomes a list of rows with label and value.
import { Badge } from "@pos/ui/ui/badge";
import { Table, TableBody, TableCell, TableFooter, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import CaretDownIcon from "phosphor-svelte/lib/CaretDown";
import CaretUpIcon from "phosphor-svelte/lib/CaretUp";
import CaretUpDownIcon from "phosphor-svelte/lib/CaretUpDown";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { dateTimeIn } from "../time.js";
import Amount from "./amount.svelte";
import { type Column, isNumeric, naturalDir, sortValue } from "./columns.js";
import { count, day, HIDDEN, nextSort, quantity, type SortDir, sortRows } from "./format.js";

let {
  columns,
  rows,
  totals,
  key,
  timezone = "Asia/Jakarta",
  initialSort = null,
  label,
  testid,
}: {
  columns: Column<T>[];
  rows: T[];
  totals?: T | null;
  key: (row: T) => string;
  timezone?: string;
  initialSort?: { key: string; dir: SortDir } | null;
  label: string;
  testid?: string;
} = $props();

const m = messages.reports;

// svelte-ignore state_referenced_locally
let sort = $state<{ key: string; dir: SortDir } | null>(initialSort);

const sorted = $derived.by(() => {
  const column = sort ? columns.find((c) => c.key === sort?.key) : undefined;
  if (!column || !sort) return rows;
  return sortRows(rows, (row) => sortValue(column, row), sort.dir);
});

const titleColumn = $derived(columns.find((c) => c.mobile === "title") ?? columns[0]);
const mobileColumns = $derived(columns.filter((c) => c !== titleColumn && c.mobile !== "hide"));
const sortable = $derived(columns.filter((c) => c.sortable !== false));

function toggle(column: Column<T>) {
  sort = nextSort(sort, column.key, naturalDir(column.kind));
}

function ariaSort(column: Column<T>): "ascending" | "descending" | "none" {
  if (sort?.key !== column.key) return "none";
  return sort.dir === "asc" ? "ascending" : "descending";
}

function onMobileSort(event: Event) {
  const [k, dir] = (event.currentTarget as HTMLSelectElement).value.split(":");
  sort = k ? { key: k, dir: dir === "asc" ? "asc" : "desc" } : null;
}

function textOf(column: Column<T>, row: T): string {
  const v = column.value(row);
  switch (column.kind) {
    case "count":
      return count(typeof v === "number" ? v : null);
    case "qty":
      return quantity(typeof v === "string" ? v : null);
    case "day":
      return day(typeof v === "string" ? v : null);
    case "datetime":
      return typeof v === "string" ? dateTimeIn(v, timezone) || HIDDEN : HIDDEN;
    default:
      return v === null || v === undefined || v === "" ? HIDDEN : String(v);
  }
}

function amountOf(column: Column<T>, row: T): number | null {
  const v = column.value(row);
  return typeof v === "number" ? v : null;
}
</script>

{#snippet cell(column: Column<T>, row: T)}
  {#if column.kind === "money" || column.kind === "variance"}
    <Amount value={amountOf(column, row)} signed={column.kind === "variance"} hiddenReason={column.hiddenReason} />
  {:else if column.kind === "badge"}
    <Badge variant={column.tone?.(row) ?? "secondary"}>{textOf(column, row)}</Badge>
  {:else if isNumeric(column.kind)}
    <span class="num">{textOf(column, row)}</span>
  {:else}
    <span class="grid">
      <span class="truncate">{textOf(column, row)}</span>
      {#if column.sub}{@const sub = column.sub(row)}{#if sub}<span class="truncate text-xs text-muted-foreground">{sub}</span>{/if}{/if}
    </span>
  {/if}
{/snippet}

<div class="hidden overflow-x-auto rounded-xl border border-border bg-card md:block" data-testid={testid}>
  <Table aria-label={label}>
    <TableHeader>
      <TableRow>
        {#each columns as column (column.key)}
          <TableHead numeric={isNumeric(column.kind)} aria-sort={column.sortable === false ? undefined : ariaSort(column)}>
            {#if column.sortable === false}
              {column.label}
            {:else}
              <button
                type="button"
                class="inline-flex items-center gap-1 rounded hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring"
                aria-label={fill(m.sortBy, { column: column.label })}
                onclick={() => toggle(column)}
              >
                {column.label}
                {#if sort?.key === column.key}
                  {#if sort.dir === "asc"}<CaretUpIcon class="size-3" aria-hidden="true" />{:else}<CaretDownIcon class="size-3" aria-hidden="true" />{/if}
                {:else}
                  <CaretUpDownIcon class="size-3 opacity-40" aria-hidden="true" />
                {/if}
              </button>
            {/if}
          </TableHead>
        {/each}
      </TableRow>
    </TableHeader>
    <TableBody>
      {#each sorted as row (key(row))}
        <TableRow data-testid="report-row">
          {#each columns as column (column.key)}
            <TableCell numeric={isNumeric(column.kind)} class="text-[13px]">{@render cell(column, row)}</TableCell>
          {/each}
        </TableRow>
      {/each}
    </TableBody>
    {#if totals}
      <TableFooter>
        <TableRow data-testid="report-total">
          {#each columns as column, i (column.key)}
            <TableCell numeric={isNumeric(column.kind)} class="text-[13px]">
              {#if i === 0}{m.total}{:else if isNumeric(column.kind)}{@render cell(column, totals)}{/if}
            </TableCell>
          {/each}
        </TableRow>
      </TableFooter>
    {/if}
  </Table>
</div>

<div class="grid gap-2 md:hidden">
  {#if sortable.length > 1}
    <select
      class="h-9 justify-self-end rounded-md border border-input bg-card px-2.5 text-sm"
      aria-label={label}
      value={sort ? `${sort.key}:${sort.dir}` : ""}
      onchange={onMobileSort}
    >
      {#each sortable as column (column.key)}
        <option value={`${column.key}:${naturalDir(column.kind)}`}>{fill(m.sortBy, { column: column.label })}</option>
      {/each}
    </select>
  {/if}
  <ul class="grid divide-y divide-border-2 rounded-xl border border-border bg-card" aria-label={label}>
    {#each sorted as row (key(row))}
      <li class="grid gap-1.5 px-3.5 py-3">
        <span class="text-[14px] font-medium">{@render cell(titleColumn, row)}</span>
        <dl class="grid grid-cols-2 gap-x-3 gap-y-1 text-[13px]">
          {#each mobileColumns as column (column.key)}
            <dt class="text-muted-foreground">{column.label}</dt>
            <dd class="text-end">{@render cell(column, row)}</dd>
          {/each}
        </dl>
      </li>
    {/each}
    {#if totals}
      <li class="grid gap-1.5 bg-muted px-3.5 py-3">
        <span class="text-[14px] font-semibold">{m.total}</span>
        <dl class="grid grid-cols-2 gap-x-3 gap-y-1 text-[13px]">
          {#each mobileColumns.filter((c) => isNumeric(c.kind)) as column (column.key)}
            <dt class="text-muted-foreground">{column.label}</dt>
            <dd class="text-end font-medium">{@render cell(column, totals)}</dd>
          {/each}
        </dl>
      </li>
    {/if}
  </ul>
</div>
