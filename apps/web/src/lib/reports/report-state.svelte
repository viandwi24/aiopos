<script lang="ts" generics="T extends { devices_not_synced?: string[] }">
// The frame of one report: skeleton while the first read runs, the refusal or failure with a retry, the
// warning when tablets have not sent everything yet (CORE-32 invariant 3), then the report itself.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import WarningIcon from "phosphor-svelte/lib/Warning";
import type { Snippet } from "svelte";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { type ReportLoad, reportFilter } from "./state.svelte.js";

let { load, retry, children }: { load: ReportLoad<T>; retry: () => void; children: Snippet<[T]> } = $props();

const m = messages.reports;
const notSynced = $derived(load.data?.devices_not_synced ?? []);
</script>

{#if reportFilter.filter !== null && reportFilter.query === null}
  <!-- The filter bar says what is wrong with the range. -->
{:else if load.error && !load.loading}
  {#if load.forbidden}
    <Alert><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {load.error}
        <Button size="sm" variant="outline" onclick={retry}>{messages.common.retry}</Button>
      </AlertDescription>
    </Alert>
  {/if}
{:else if load.data === null}
  <div class="grid gap-3" role="status" aria-label={m.loading}>
    <Skeleton class="h-24 w-full" />
    {#each [0, 1, 2, 3] as n (n)}<Skeleton class="h-10 w-full" />{/each}
  </div>
{:else}
  {#if notSynced.length > 0}
    <div class="flex items-start gap-2 rounded-lg border border-warning bg-warning-soft px-3 py-2 text-[13px] text-warning-text" role="status" data-testid="report-not-synced">
      <WarningIcon class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
      <span>{fill(m.notSynced, { devices: notSynced.join(", ") })}</span>
    </div>
  {/if}
  <div class="grid gap-[14px] transition-opacity" class:opacity-60={load.loading} aria-busy={load.loading}>
    {@render children(load.data)}
  </div>
{/if}
