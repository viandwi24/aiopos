<script lang="ts">
// One member: balance, the points history (newest first, more on demand), and a manual correction with a reason.
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import { type LedgerEntry, type LoyaltyApi, loyaltyProblemText, type Member } from "./api.js";

type Props = {
  open: boolean;
  member: Member | null;
  api: LoyaltyApi;
  canManage: boolean;
  onchanged: () => void;
};
let { open = $bindable(), member, api, canManage, onchanged }: Props = $props();
const s = messages.loyalty.members;

let entries = $state<LedgerEntry[]>([]);
let balance = $state(0);
let next = $state<string | null>(null);
let points = $state("");
let note = $state("");
let error = $state<string | null>(null);
let busy = $state(false);
// One id per correction: a retry after a dropped connection sends the same id, so it is never counted twice.
let adjustId = $state(uuidv7());
let shownFor = $state<string | null>(null);

$effect(() => {
  if (!open || !member) {
    shownFor = null;
    return;
  }
  if (shownFor === member.customer_id) return;
  shownFor = member.customer_id;
  entries = [];
  next = null;
  balance = member.points;
  points = "";
  note = "";
  error = null;
  void load(false);
});

async function load(more: boolean) {
  if (!member) return;
  const result = await api.member(member.customer_id, more ? (next ?? undefined) : undefined);
  if (!result.ok) {
    error = loyaltyProblemText(result.problem);
    return;
  }
  balance = result.data.member.points;
  entries = more ? [...entries, ...result.data.entries] : result.data.entries;
  next = result.data.next_before;
}

async function adjust(event: SubmitEvent) {
  event.preventDefault();
  if (busy || !member) return;
  error = null;
  const n = /^-?\d{1,9}$/.test(points.trim()) ? Number(points.trim()) : 0;
  if (n === 0 || note.trim() === "") {
    error = s.invalidAdjust;
    return;
  }
  busy = true;
  const result = await api.adjust(member.customer_id, { id: adjustId, points: n, note: note.trim() });
  busy = false;
  if (!result.ok) {
    error = loyaltyProblemText(result.problem);
    return;
  }
  toast.success(s.adjusted);
  adjustId = uuidv7();
  points = "";
  note = "";
  await load(false);
  onchanged();
}

const when = (iso: string) =>
  new Date(iso).toLocaleString("id-ID", { dateStyle: "medium", timeStyle: "short" });
</script>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader><SheetTitle>{member?.name ?? ""}</SheetTitle></SheetHeader>
    {#if member}
      <div class="grid content-start gap-4 px-[22px] pb-[22px]" data-testid="member-sheet">
        <p class="text-[15px] font-medium" data-testid="member-balance">{fill(s.balance, { points: balance })}</p>
        {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
        {#if canManage}
          <form class="grid gap-3 rounded-lg border border-border p-3" onsubmit={adjust} novalidate data-testid="adjust-form">
            <p class="text-[13px] font-medium">{s.adjust}</p>
            <Field label={s.adjustPoints} hint={s.adjustHint} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={points} data-testid="adjust-points" />
            <Field label={s.adjustNote} placeholder={s.adjustNotePlaceholder} maxlength={200} autocomplete="off" bind:value={note} data-testid="adjust-note" />
            <div><Button type="submit" disabled={busy} data-testid="adjust-submit">{s.adjustSave}</Button></div>
          </form>
        {/if}
        <h3 class="text-[13px] font-medium">{s.history}</h3>
        {#if entries.length === 0}
          <p class="text-[13px] text-muted-foreground">{s.historyEmpty}</p>
        {:else}
          <ul class="grid gap-1" data-testid="member-history">
            {#each entries as e (e.id)}
              <li class="flex items-baseline justify-between gap-3 border-b border-border py-1.5 text-[13px]">
                <span class="min-w-0"><span class="font-medium">{s.kinds[e.kind]}</span>{#if e.note}<span class="text-muted-foreground"> · {e.note}</span>{/if}<br /><span class="text-[12px] text-muted-foreground">{when(e.created_at)}</span></span>
                <span class="num shrink-0 font-medium {e.points < 0 ? 'text-destructive-text' : ''}">{e.points > 0 ? "+" : ""}{e.points}</span>
              </li>
            {/each}
          </ul>
          {#if next}<div><Button variant="outline" onclick={() => load(true)}>{s.more}</Button></div>{/if}
        {/if}
      </div>
    {/if}
  </SheetContent>
</Sheet>
