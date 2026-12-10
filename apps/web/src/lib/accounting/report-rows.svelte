<script lang="ts">
// A block of accounts with their amounts and a total line, for profit and loss and the balance sheet.
import { messages } from "#lib";
import Amount from "../reports/amount.svelte";
import type { ReportRow } from "./api.js";

let {
  title,
  rows,
  total,
  totalLabel,
  testid,
}: { title: string; rows: ReportRow[]; total: number; totalLabel: string; testid: string } = $props();
</script>

<section class="grid gap-1" data-testid={testid}>
  <h3 class="text-[13px] font-semibold text-foreground-2">{title}</h3>
  {#each rows as r (r.account_id)}
    <div class="flex justify-between gap-3 border-b border-border py-1.5 text-[13.5px]">
      <span><span class="font-mono text-muted-foreground">{r.code}</span> {r.name}</span>
      <Amount value={r.amount} class="font-mono" />
    </div>
  {:else}
    <p class="py-1.5 text-[13px] text-muted-foreground">{messages.accounting.pl.empty}</p>
  {/each}
  <div class="flex justify-between gap-3 py-1.5 text-[13.5px] font-semibold">
    <span>{totalLabel}</span>
    <Amount value={total} class="font-mono" />
  </div>
</section>
