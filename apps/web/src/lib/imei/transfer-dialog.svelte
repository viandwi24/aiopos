<script lang="ts">
// Move the chosen units to another outlet. The core stock of their variants follows through a stock transfer; the
// id is made once per dialog, so a resend after a failure finishes the same move instead of doing it twice.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { Input } from "@pos/ui/ui/input";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import Select from "../ui/select.svelte";
import { type ImeiApi, type ImeiUnit, imeiProblemText } from "./api.js";

let {
  open = $bindable(),
  units,
  outlets,
  api,
  ondone,
}: {
  open: boolean;
  units: ImeiUnit[];
  outlets: { id: string; name: string }[];
  api: ImeiApi;
  ondone: () => void;
} = $props();
const m = messages.imei.transfer;

let toId = $state("");
let note = $state("");
let error = $state<string | null>(null);
let busy = $state(false);
let moveId = $state(uuidv7());

const fromIds = $derived([...new Set(units.map((u) => u.outlet_id))]);
const fromId = $derived(fromIds.length === 1 ? (fromIds[0] ?? "") : "");
const targets = $derived(outlets.filter((o) => o.id !== fromId));
const nameOf = (id: string) => outlets.find((o) => o.id === id)?.name ?? "";

$effect(() => {
  if (open) return;
  toId = "";
  note = "";
  error = null;
  moveId = uuidv7();
});

async function submit() {
  if (fromId === "") {
    error = m.mixed;
    return;
  }
  if (toId === "") {
    error = m.pickTo;
    return;
  }
  busy = true;
  error = null;
  const r = await api.transfer({
    id: moveId,
    from_outlet_id: fromId,
    to_outlet_id: toId,
    unit_ids: units.map((u) => u.id),
    ...(note.trim() ? { note: note.trim() } : {}),
  });
  busy = false;
  if (!r.ok) {
    error = imeiProblemText(r.problem);
    return;
  }
  const n = r.data.moved + r.data.already_moved;
  toast.success(
    r.data.stock_transfer_number
      ? fill(m.doneStock, { n, number: r.data.stock_transfer_number })
      : fill(m.done, { n }),
  );
  ondone();
  open = false;
}
</script>

<Dialog.Root bind:open>
  <Dialog.Content>
    <Dialog.Header>
      <Dialog.Title>{fill(m.title, { n: units.length })}</Dialog.Title>
      <Dialog.Description>{m.lead}</Dialog.Description>
    </Dialog.Header>
    <div class="grid gap-3">
      {#if fromId === ""}
        <Alert variant="warning" role="alert"><AlertDescription>{m.mixed}</AlertDescription></Alert>
      {:else}
        <p class="text-[13px]">{m.from}: <strong>{nameOf(fromId)}</strong></p>
      {/if}
      <Select label={m.to} bind:value={toId} data-testid="imei-transfer-to">
        <option value="">-</option>
        {#each targets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
      </Select>
      <label class="grid gap-1.5 text-[13px] font-medium">
        {m.note}
        <Input bind:value={note} maxlength={200} />
      </label>
      {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
    </div>
    <Dialog.Footer>
      <Button variant="ghost" onclick={() => (open = false)}>{m.cancel}</Button>
      <Button onclick={submit} disabled={busy || fromId === ""} data-testid="imei-transfer-submit">{m.submit}</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
