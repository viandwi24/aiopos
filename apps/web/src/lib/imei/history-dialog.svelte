<script lang="ts">
// The history of one unit (received, sold, returned) and the two corrections an owner may make.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { Input } from "@pos/ui/ui/input";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { type ImeiApi, type ImeiHistory, imeiProblemText } from "./api.js";

let {
  open = $bindable(),
  unitId,
  api,
  onchanged,
}: { open: boolean; unitId: string | null; api: ImeiApi; onchanged: () => void } = $props();
const m = messages.imei.history;
const ev = messages.imei.events;
const st = messages.imei.statuses;

let detail = $state<ImeiHistory | null>(null);
let note = $state("");
let error = $state<string | null>(null);
let busy = $state(false);
let shownFor = $state<string | null>(null);

$effect(() => {
  if (!open || !unitId) {
    shownFor = null;
    return;
  }
  if (shownFor === unitId) return;
  shownFor = unitId;
  detail = null;
  error = null;
  note = "";
  void load(unitId);
});

async function load(id: string) {
  const r = await api.history(id);
  if (!r.ok) {
    error = imeiProblemText(r.problem);
    return;
  }
  detail = r.data;
}

async function act(action: "restock" | "return") {
  if (!detail) return;
  busy = true;
  error = null;
  const r = await api.act(detail.unit.id, action, note.trim());
  busy = false;
  if (!r.ok) {
    error = imeiProblemText(r.problem);
    return;
  }
  detail = r.data;
  note = "";
  toast.success(m.acted);
  onchanged();
}

const when = (iso: string) =>
  new Date(iso).toLocaleString("id-ID", { dateStyle: "medium", timeStyle: "short" });
</script>

<Dialog.Root bind:open>
  <Dialog.Content>
    {#if detail}
      <Dialog.Header>
        <Dialog.Title>{fill(m.title, { serial: detail.unit.serial })}</Dialog.Title>
        <Dialog.Description>{detail.unit.product_name}{detail.unit.variant_name ? ` · ${detail.unit.variant_name}` : ""} · {st[detail.unit.status as keyof typeof st]}</Dialog.Description>
      </Dialog.Header>
      <ol class="grid gap-2" data-testid="imei-history">
        {#each detail.events as e (e.id)}
          <li class="rounded-md border border-border px-3 py-2 text-[14px]">
            <div class="font-medium">{ev[e.event as keyof typeof ev] ?? e.event}</div>
            <div class="text-[13px] text-muted-foreground">{when(e.created_at)}{e.note ? ` · ${e.note}` : ""}</div>
            {#if e.order_id}<div class="num text-[12px] text-muted-foreground">{fill(m.order, { id: e.order_id.slice(0, 8) })}</div>{/if}
          </li>
        {/each}
      </ol>
      {#if detail.unit.status !== "in_stock"}
        <label class="grid gap-1.5 text-[13px] font-medium">
          {m.note}
          <Input bind:value={note} maxlength={200} />
        </label>
      {/if}
      {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
      <Dialog.Footer>
        {#if detail.unit.status === "returned"}
          <Button onclick={() => act("restock")} disabled={busy} data-testid="imei-restock">{m.restock}</Button>
        {:else if detail.unit.status === "sold"}
          <Button variant="outline" onclick={() => act("return")} disabled={busy} data-testid="imei-return">{m.markReturned}</Button>
        {/if}
        <Button variant="ghost" onclick={() => (open = false)}>{m.close}</Button>
      </Dialog.Footer>
    {:else if error}
      <Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>
    {/if}
  </Dialog.Content>
</Dialog.Root>
