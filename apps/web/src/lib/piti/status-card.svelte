<script lang="ts">
// The one status card of QRIS activation (CORE-38): the state in words, what to do next, Piti's note when it refused
// something, and "Perbarui status" which asks Piti again. The words never name a fee or a legal term.
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import ArrowsClockwiseIcon from "phosphor-svelte/lib/ArrowsClockwise";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { dateTimeIn } from "../time.js";
import Panel from "../ui/panel.svelte";
import type { Merchant, Verification } from "./api.js";
import { activationState, stateTone } from "./rules.js";

let {
  merchant,
  verification,
  tz,
  busy,
  onrefresh,
}: {
  merchant: Merchant;
  verification: Verification | null;
  tz: string;
  busy: boolean;
  onrefresh: () => void;
} = $props();

const m = messages.piti;
const state = $derived(activationState(merchant));
const notes = $derived(
  [verification?.review_note, ...(verification?.review_items ?? []).map((i) => i.note)].filter(
    (n): n is string => typeof n === "string" && n !== "",
  ),
);
</script>

<Panel title={m.status.title} testid="piti-status">
  {#snippet action()}
    {#if merchant.registered}
      <Button size="sm" variant="outline" disabled={busy} onclick={onrefresh} data-testid="piti-refresh">
        <ArrowsClockwiseIcon aria-hidden="true" />{busy ? m.refreshing : m.refresh}
      </Button>
    {/if}
  {/snippet}
  <div class="flex flex-wrap items-center gap-2">
    <Badge variant={stateTone(state)} data-testid="piti-state" data-state={state}>{m.status[state]}</Badge>
    {#if merchant.mode}<Badge variant="outline">{m.mode[merchant.mode]}</Badge>{/if}
    {#if merchant.nmid}<span class="text-xs text-muted-foreground">{m.nmid} <span class="num">{merchant.nmid}</span></span>{/if}
  </div>
  <p class="text-[13px] text-foreground-2">{m.statusHelp[state]}</p>
  {#if (state === "rejected" || state === "draft") && notes.length > 0}
    <div class="grid gap-1 rounded-lg border border-border bg-muted p-3 text-[13px]" data-testid="piti-notes">
      <p class="font-medium">{m.reviewNote}</p>
      <ul class="grid gap-0.5">{#each notes as note, i (i)}<li>{note}</li>{/each}</ul>
    </div>
  {/if}
  {#if merchant.last_synced_at}
    <p class="text-xs text-muted-foreground">{fill(m.lastSynced, { when: dateTimeIn(merchant.last_synced_at, tz) })}</p>
  {/if}
  <p class="text-[13px] text-muted-foreground">{m.money}</p>
</Panel>
