<script lang="ts" module>
export type ShiftView = "home" | "open" | "move" | "move_confirm" | "close" | "close_confirm" | "closed";
</script>

<script lang="ts">
// Shift and cash drawer (K-03 open, K-16 cash in/out, K-17 blind close) in one dialog with a few views.
// Every money action ends in a confirmation that names the amount (docs/ux/ux-principles.md section 3).
// The close is blind (CORE-27): the screen never shows expected cash or variance; the server tells the owner.
import type { Row } from "@pos/sync";
import { AmountPad, digitsToAmount, formatIDR, SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import ArrowDownIcon from "phosphor-svelte/lib/ArrowDown";
import ArrowLeftIcon from "phosphor-svelte/lib/ArrowLeft";
import ArrowUpIcon from "phosphor-svelte/lib/ArrowUp";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import LockKeyIcon from "phosphor-svelte/lib/LockKey";
import { toast } from "#lib/toast.svelte.js";
import { fill, messages } from "#lib";
import { checkMovement, MAX_CASH_NOTE, MOVEMENT_CATEGORIES, type MovementCategory, type MovementKind } from "../cash";
import { formatClock } from "../clock";
import type { ApprovalGrant } from "../approval";
import type { Shift } from "../types";

const m = messages.kasir.drawer;

type MoveResult = "ok" | "no_shift" | "needs_approval" | "expired" | "invalid" | "busy" | "failed";
type SimpleResult = "ok" | "no_shift" | "invalid" | "busy" | "failed";

interface Props {
  open: boolean;
  /** Where the dialog starts each time it opens. */
  start?: ShiftView;
  shift: Shift | null;
  timeZone: string;
  onstart: (openingCash: number) => Promise<SimpleResult>;
  onrecord: (
    input: { kind: MovementKind; amount: number; category: MovementCategory; note: string },
    grant?: ApprovalGrant,
  ) => Promise<MoveResult>;
  /** Cash out without `cash.pay_out`: ask a supervisor's PIN (approval dialog); null when cancelled. */
  askApproval?: (amount: number) => Promise<ApprovalGrant | null>;
  onclose: (counted: number, note: string) => Promise<SimpleResult>;
  loadMovements: () => Promise<Row[]>;
}

let {
  open = $bindable(),
  start = "home",
  shift,
  timeZone,
  onstart,
  onrecord,
  onclose,
  loadMovements,
  askApproval,
}: Props = $props();

let view = $state<ShiftView>("home");
let digits = $state("");
let kind = $state<MovementKind>("pay_in");
let category = $state<MovementCategory>("receh");
let note = $state("");
let busy = $state(false);
let problem = $state<string | null>(null);
let movements = $state<Row[]>([]);

const amount = $derived(digitsToAmount(digits));
const moveProblem = $derived(checkMovement({ kind, amount, category, note }));
const categoryOptions = $derived(MOVEMENT_CATEGORIES.map((c) => ({ value: c, label: m.move.categories[c] })));
const kindOptions = $derived([
  { value: "pay_in" as const, label: m.move.pay_in },
  { value: "pay_out" as const, label: m.move.pay_out },
]);

// Each opening starts clean, at the asked view.
$effect(() => {
  if (!open) return;
  go(start);
});

$effect(() => {
  if (open && view === "home" && shift) {
    const id = shift.id;
    loadMovements().then((rows) => {
      if (shift?.id === id) movements = rows;
    });
  }
});

function go(next: ShiftView, moveKind?: MovementKind): void {
  if (next === "open" || next === "close" || next === "move") digits = "";
  if (next === "move") {
    kind = moveKind ?? kind;
    category = kind === "pay_in" ? "receh" : "belanja";
    note = "";
  }
  if (next === "close") note = "";
  problem = null;
  busy = false;
  view = next;
}

function explain(result: MoveResult): string {
  switch (result) {
    case "needs_approval":
      return m.move.needsApproval;
    case "expired":
      return m.move.expired;
    case "no_shift":
      return m.move.noShift;
    case "busy":
      return m.busy;
    default:
      return m.failed;
  }
}

async function run<T extends string>(task: () => Promise<T>, ok: (r: T) => void): Promise<void> {
  if (busy) return;
  busy = true;
  problem = null;
  try {
    const r = await task();
    if (r === "ok") ok(r);
    else problem = explain(r as MoveResult);
  } finally {
    busy = false;
  }
}

function startShift(cash: number): void {
  void run(
    () => onstart(cash),
    () => {
      toast.success(fill(m.open.done, { amount: formatIDR(cash) }));
      open = false;
    },
  );
}

function record(): void {
  const input = { kind, amount, category, note };
  void run(
    async () => {
      const first = await onrecord(input);
      // CORE-07 rule 1: ask for the supervisor PIN instead of refusing.
      if (first !== "needs_approval" || !askApproval) return first;
      const grant = await askApproval(amount);
      if (!grant) return "needs_approval";
      return onrecord(input, grant);
    },
    () => {
      toast.success(fill(m.move.done, { kind: m.move[kind], amount: formatIDR(amount) }));
      go("home");
    },
  );
}

function closeShift(): void {
  void run(
    () => onclose(amount, note),
    () => {
      view = "closed";
    },
  );
}

const sign = (row: Row) => (row.kind === "pay_out" ? "−" : "+");
</script>

<Dialog.Root bind:open>
  <Dialog.Content showCloseButton={false} class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-[460px]" data-testid="shift-dialog">
    {#if view !== "home" && view !== "closed"}
      <div>
        <Button variant="ghost" class="-ms-2 h-[48px] px-2 text-[14px]" disabled={busy} onclick={() => go(view === "move_confirm" ? "move" : view === "close_confirm" ? "close" : "home")}>
          <ArrowLeftIcon aria-hidden="true" class="size-5" />{m.back}
        </Button>
      </div>
    {/if}

    {#if view === "home"}
      <Dialog.Header>
        <Dialog.Title>{m.title}</Dialog.Title>
        {#if shift}
          <Dialog.Description>
            <span class="num">{fill(m.since, { time: formatClock(shift.opened_at, timeZone) })}</span>
          </Dialog.Description>
        {:else}
          <Dialog.Description>{m.none}</Dialog.Description>
        {/if}
      </Dialog.Header>

      {#if shift}
        <div class="flex items-baseline justify-between rounded-lg border border-border bg-surface-sunken px-4 py-3">
          <span class="text-[14px] text-foreground-2">{m.openingCash}</span>
          <span class="num text-[18px] font-medium" data-testid="shift-opening">{formatIDR(shift.opening_cash)}</span>
        </div>
        <div class="grid grid-cols-2 gap-2">
          <Button variant="outline" class="h-[56px] text-[15px]" data-testid="cash-in" onclick={() => go("move", "pay_in")}>
            <ArrowDownIcon aria-hidden="true" class="size-5" />{m.actions.cashIn}
          </Button>
          <Button variant="outline" class="h-[56px] text-[15px]" data-testid="cash-out" onclick={() => go("move", "pay_out")}>
            <ArrowUpIcon aria-hidden="true" class="size-5" />{m.actions.cashOut}
          </Button>
        </div>
        <section class="grid gap-2" aria-label={m.movements}>
          <h3 class="text-[13px] font-medium text-foreground-2">{m.movements}</h3>
          {#if movements.length === 0}
            <p class="text-[14px] text-muted-foreground">{m.noMovements}</p>
          {:else}
            <ul class="grid max-h-[180px] overflow-y-auto rounded-lg border border-border">
              {#each movements as row (row.id)}
                <li class="flex items-center justify-between gap-3 border-b border-border-2 px-3 py-2 text-[14px] last:border-b-0">
                  <span class="min-w-0 truncate">
                    <span class="num text-foreground-2">{formatClock(String(row.created_at), timeZone)}</span>
                    {m.move[row.kind === "pay_out" ? "pay_out" : "pay_in"]} · {m.move.categories[row.category as MovementCategory] ?? row.category}{#if row.note} · {row.note}{/if}
                  </span>
                  <span class="num shrink-0 font-medium">{sign(row)}{formatIDR(Number(row.amount))}</span>
                </li>
              {/each}
            </ul>
          {/if}
        </section>
        <Dialog.Footer class="gap-2">
          <Button variant="ghost" class="h-[48px]" onclick={() => (open = false)}>{m.close}</Button>
          <Button variant="outline" class="h-[48px] border-destructive/40 text-destructive-text" data-testid="shift-close" onclick={() => go("close")}>
            <LockKeyIcon aria-hidden="true" class="size-5" />{m.actions.close}
          </Button>
        </Dialog.Footer>
      {:else}
        <Dialog.Footer class="gap-2">
          <Button variant="ghost" class="h-[48px]" onclick={() => (open = false)}>{m.close}</Button>
          <Button class="h-[48px]" data-testid="shift-open" onclick={() => go("open")}>{m.actions.open}</Button>
        </Dialog.Footer>
      {/if}
    {:else if view === "open"}
      <Dialog.Header>
        <Dialog.Title>{m.open.title}</Dialog.Title>
        <Dialog.Description>{m.open.lead}</Dialog.Description>
      </Dialog.Header>
      <AmountPad class="mx-auto" label={m.open.label} bind:value={digits} disabled={busy} submit={m.open.submit} amountTestId="shift-open-amount" onsubmit={startShift} />
    {:else if view === "move"}
      <Dialog.Header>
        <Dialog.Title>{m.move[kind]}</Dialog.Title>
        <Dialog.Description>{kind === "pay_in" ? m.move.leadIn : m.move.leadOut}</Dialog.Description>
      </Dialog.Header>
      <SegmentedControl class="w-full [&>button]:flex-1" options={kindOptions} value={kind} label={m.title} testid="move-kind" onchange={(k) => go("move", k)} />
      <div class="grid gap-1.5">
        <span class="text-[13px] font-medium">{m.move.category}</span>
        <SegmentedControl class="w-full flex-wrap [&>button]:flex-1" options={categoryOptions} value={category} label={m.move.category} testid="move-category" onchange={(c) => (category = c)} />
      </div>
      <AmountPad class="mx-auto" label={m.move.amount} bind:value={digits} showSubmit={false} amountTestId="move-amount" />
      <label class="grid gap-1.5">
        <span class="text-[13px] font-medium">{m.move.note}</span>
        <input
          type="text"
          class="h-[48px] rounded-md border border-input bg-card px-3 text-[15px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring"
          placeholder={m.move.notePlaceholder}
          maxlength={MAX_CASH_NOTE}
          data-no-scan
          bind:value={note}
        />
        {#if moveProblem === "note_required" && amount > 0}
          <span class="text-[12px] text-destructive-text" role="alert">{m.move.noteRequired}</span>
        {/if}
      </label>
      <Button class="h-[56px] text-[16px] font-semibold" disabled={moveProblem !== null} data-testid="move-next" onclick={() => go("move_confirm")}>{m.move.next}</Button>
    {:else if view === "move_confirm"}
      <Dialog.Header>
        <Dialog.Title>{fill(m.move.confirmTitle, { kind: m.move[kind].toLowerCase(), amount: formatIDR(amount) })}</Dialog.Title>
        <Dialog.Description>{m.move.confirmBody}</Dialog.Description>
      </Dialog.Header>
      <div class="grid gap-1 rounded-lg border border-border bg-surface-sunken px-4 py-3 text-[14px]">
        <p class="num text-[28px] font-medium tracking-[-0.8px]">{kind === "pay_out" ? "−" : "+"}{formatIDR(amount)}</p>
        <p class="text-foreground-2">{m.move.categories[category]}{#if note.trim()} · {note.trim()}{/if}</p>
      </div>
      <Dialog.Footer class="gap-2">
        <Button variant="outline" class="h-[48px]" disabled={busy} onclick={() => go("move")}>{m.back}</Button>
        <Button class="h-[48px]" disabled={busy} data-testid="move-confirm" onclick={record}>{m.move.confirm}</Button>
      </Dialog.Footer>
    {:else if view === "close"}
      <Dialog.Header>
        <Dialog.Title>{m.closeShift.title}</Dialog.Title>
        <Dialog.Description>{m.closeShift.lead}</Dialog.Description>
      </Dialog.Header>
      <AmountPad class="mx-auto" label={m.closeShift.label} bind:value={digits} disabled={busy} submit={m.closeShift.next} amountTestId="counted-cash" onsubmit={() => go("close_confirm")} />
      <label class="grid gap-1.5">
        <span class="text-[13px] font-medium">{m.closeShift.note}</span>
        <input
          type="text"
          class="h-[48px] rounded-md border border-input bg-card px-3 text-[15px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring"
          placeholder={m.closeShift.notePlaceholder}
          maxlength={MAX_CASH_NOTE}
          data-no-scan
          bind:value={note}
        />
      </label>
    {:else if view === "close_confirm"}
      <Dialog.Header>
        <Dialog.Title>{fill(m.closeShift.confirmTitle, { amount: formatIDR(amount) })}</Dialog.Title>
        <Dialog.Description>{m.closeShift.confirmBody}</Dialog.Description>
      </Dialog.Header>
      <Dialog.Footer class="gap-2">
        <Button variant="outline" class="h-[48px]" disabled={busy} onclick={() => go("close")}>{m.back}</Button>
        <Button variant="destructive" class="h-[48px]" disabled={busy} data-testid="shift-close-confirm" onclick={closeShift}>{m.closeShift.confirm}</Button>
      </Dialog.Footer>
    {:else if view === "closed"}
      <div class="grid justify-items-center gap-3 py-4 text-center" data-testid="shift-closed">
        <CheckCircleIcon aria-hidden="true" class="size-10 text-success-text" weight="fill" />
        <Dialog.Title class="text-[20px]">{m.closeShift.doneTitle}</Dialog.Title>
        <Dialog.Description class="max-w-[320px]">{m.closeShift.doneBody}</Dialog.Description>
      </div>
      <Button class="h-[56px] text-[16px] font-semibold" onclick={() => (open = false)}>{m.close}</Button>
    {/if}

    {#if problem}
      <Alert variant="warning" role="alert" data-testid="shift-problem"><AlertDescription>{problem}</AlertDescription></Alert>
    {/if}
  </Dialog.Content>
</Dialog.Root>
