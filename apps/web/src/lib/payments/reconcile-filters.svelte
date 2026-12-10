<script lang="ts">
// The filters shared by the match list and the settlement report: provider, status (list only), day range.
import { Input } from "@pos/ui/ui/input";
import { messages } from "#lib";
import type { ProviderInfo, ReconFilter } from "./reconcile-api.js";
import { STATUSES, statusText } from "./reconcile-rules.js";

let {
  filter = $bindable(),
  providers,
  withStatus = true,
}: { filter: ReconFilter; providers: ProviderInfo[]; withStatus?: boolean } = $props();

const m = messages.reconcile.filters;
const selectClass =
  "h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring";
</script>

<div class="flex flex-wrap items-end gap-3">
  <label class="grid gap-1 text-[13px] font-medium">
    {m.provider}
    <select class={selectClass} bind:value={filter.provider} data-testid="recon-provider">
      <option value="">{m.allProviders}</option>
      {#each providers as p (p.code)}<option value={p.code}>{p.code}</option>{/each}
    </select>
  </label>
  {#if withStatus}
    <label class="grid gap-1 text-[13px] font-medium">
      {m.status}
      <select class={selectClass} bind:value={filter.status} data-testid="recon-status">
        <option value="">{m.allStatuses}</option>
        {#each STATUSES as s (s)}<option value={s}>{statusText(s)}</option>{/each}
      </select>
    </label>
  {/if}
  <label class="grid gap-1 text-[13px] font-medium">
    {m.from}
    <Input type="date" bind:value={filter.from} />
  </label>
  <label class="grid gap-1 text-[13px] font-medium">
    {m.to}
    <Input type="date" bind:value={filter.to} />
  </label>
</div>
