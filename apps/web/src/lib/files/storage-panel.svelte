<script lang="ts">
// "Penyimpanan" block of Pengaturan > Data (PAR-01): bytes in use out of the quota, no buy button.
import { Skeleton } from "@pos/ui/ui/skeleton";
import { onMount } from "svelte";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import Panel from "../ui/panel.svelte";
import type { FilesApi, StorageUsage } from "./api.js";
import { formatBytes, usedPercent } from "./rules.js";

let { api }: { api: FilesApi } = $props();

const t = messages.files.storage;
let usage = $state<StorageUsage | null>(null);
let failed = $state(false);

onMount(async () => {
  const result = await api.usage();
  if (result.ok) usage = result.data;
  else failed = true;
});

const percent = $derived(usage ? usedPercent(usage.used_bytes, usage.quota_bytes) : 0);
</script>

<Panel title={t.title} description={t.lead} testid="storage-panel">
  {#if usage}
    <div class="grid gap-2">
      <div class="flex flex-wrap items-baseline justify-between gap-2 text-[14px]">
        <span><span class="num text-[18px] font-semibold">{formatBytes(usage.used_bytes)}</span> {fill(t.of, { quota: formatBytes(usage.quota_bytes) })}</span>
        <span class="text-[13px] text-muted-foreground">{fill(t.files, { n: usage.file_count })} · {fill(t.percent, { n: percent })}</span>
      </div>
      <div class="h-2 overflow-hidden rounded-full bg-secondary" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent} aria-label={t.title}>
        <div class="h-full rounded-full {percent >= 90 ? 'bg-destructive' : 'bg-primary'}" style="width: {Math.max(percent, usage.used_bytes > 0 ? 2 : 0)}%"></div>
      </div>
      {#if percent >= 90}<p class="text-[13px] text-destructive-text">{t.nearFull}</p>{/if}
    </div>
  {:else if failed}
    <p class="text-[13px] text-destructive-text" role="alert">{t.loadError}</p>
  {:else}
    <Skeleton class="h-10 w-full" />
  {/if}
</Panel>
