<script lang="ts">
// MDR table of the settings, "Pembayaran" tab (PAR-23): the owner types the percent and/or fixed rupiah per
// transaction of a non-cash method, from a date. Never prefilled; rows are never edited (a new row from a later
// date, or the same date, replaces the old one in the reports).
import { Field, formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { toast } from "@pos/ui/ui/sonner";
import { onMount } from "svelte";
import { messages } from "#lib";
import { parseRupiah } from "../catalog/price.js";
import { fill } from "../catalog/text.js";
import { parsePercent, percentText } from "../commission/pure.js";
import { dayIn } from "../home/summary.js";
import { uuidv7 } from "../ids.js";
import { day as dayText } from "../reports/format.js";
import { businessStore } from "../shell/instance.js";
import Panel from "../ui/panel.svelte";
import Select from "../ui/select.svelte";
import type { MdrRate, PaymentMethodsApi } from "./api.js";
import { paymentMethodProblemText } from "./rules.js";

let { api }: { api: PaymentMethodsApi } = $props();

const m = messages.paymentMethods.mdr;

let rows = $state<MdrRate[]>([]);
let choices = $state<{ code: string; name: string }[]>([]);
let loadError = $state<string | null>(null);
let method = $state("");
let pct = $state("");
let fixed = $state("");
let from = $state("");
let note = $state("");
let id = $state(uuidv7());
let busy = $state(false);
let formError = $state<string | null>(null);

async function load() {
  const [a, b] = await Promise.all([api.mdr(), api.list()]);
  if (!a.ok) {
    loadError = paymentMethodProblemText(a.problem);
    return;
  }
  loadError = null;
  rows = a.data;
  if (b.ok)
    choices = b.data
      .filter((x) => x.kind !== "cash" && x.kind !== "receivable")
      .map((x) => ({ code: x.code, name: x.name }));
}

onMount(() => {
  from = dayIn(businessStore.timezone);
  void load();
});

// The row in force today for each method: the newest effective date not after today (the list is newest first).
const today = $derived(dayIn(businessStore.timezone));
const inForce = $derived(
  new Set(
    [...new Set(rows.map((r) => r.method_code))].map(
      (code) => rows.find((r) => r.method_code === code && r.effective_from <= today)?.id ?? "",
    ),
  ),
);

async function save(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  const bp = parsePercent(pct === "" ? "0" : pct);
  const rp = fixed.trim() === "" ? 0 : parseRupiah(fixed);
  if (method === "" || bp === null || rp === null || from === "") {
    formError = m.invalid;
    return;
  }
  formError = null;
  busy = true;
  const a = await api.addMdr({
    id,
    method_code: method,
    pct_bp: bp,
    fixed_amount: rp,
    effective_from: from,
    note: note.trim(),
  });
  busy = false;
  if (!a.ok) {
    formError = paymentMethodProblemText(a.problem);
    return;
  }
  toast.success(m.saved);
  id = uuidv7();
  pct = "";
  fixed = "";
  note = "";
  await load();
}
</script>

<Panel title={m.title}>
  <div class="grid gap-4" data-testid="mdr-panel">
    <p class="max-w-2xl text-[13px] text-foreground-2">{m.lead}</p>
    {#if loadError}<Alert variant="destructive" role="alert"><AlertDescription>{loadError}</AlertDescription></Alert>{/if}

    {#if choices.length === 0}
      <p class="text-[13px] text-muted-foreground">{m.noMethods}</p>
    {/if}
    <form class="grid gap-3 sm:grid-cols-2" onsubmit={save} novalidate data-testid="mdr-form">
      {#if formError}<Alert class="sm:col-span-2" variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>{/if}
      <Select label={m.method} bind:value={method} data-testid="mdr-method">
        <option value="">{m.pickMethod}</option>
        {#each choices as c (c.code)}<option value={c.code}>{c.name}</option>{/each}
      </Select>
      <label class="grid gap-1.5 text-[13px] font-medium">{m.from}<input type="date" class="h-9 rounded-md border border-input bg-card px-2.5 font-mono text-sm" bind:value={from} data-testid="mdr-from" /></label>
      <Field label={m.percent} inputmode="decimal" autocomplete="off" class="[&_input]:font-mono" bind:value={pct} data-testid="mdr-pct" />
      <Field label={m.fixed} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={fixed} data-testid="mdr-fixed" />
      <p class="text-[12px] text-muted-foreground sm:col-span-2">{m.hint}</p>
      <Field class="sm:col-span-2" label={m.note} maxlength={200} autocomplete="off" bind:value={note} />
      <div class="sm:col-span-2"><Button type="submit" disabled={busy || choices.length === 0} data-testid="mdr-save">{busy ? m.adding : m.add}</Button></div>
    </form>

    <section class="grid gap-2" data-testid="mdr-history">
      <h3 class="text-[14px] font-semibold">{m.historyTitle}</h3>
      {#if rows.length === 0}
        <p class="text-[13px] text-muted-foreground" data-testid="mdr-empty">{m.empty}</p>
      {:else}
        <ul class="grid gap-1.5">
          {#each rows as r (r.id)}
            <li class="flex flex-wrap items-center gap-2 rounded-lg border border-border px-3 py-2 text-[13px]">
              <span class="font-medium">{r.method_name}</span>
              <span class="font-mono">{fill(m.line, { pct: percentText(r.pct_bp), fixed: formatIDR(r.fixed_amount) })}</span>
              <span class="text-muted-foreground">· {dayText(r.effective_from)}</span>
              {#if inForce.has(r.id)}<Badge variant="secondary">{m.current}</Badge>{/if}
              {#if r.note}<span class="text-muted-foreground">· {r.note}</span>{/if}
            </li>
          {/each}
        </ul>
      {/if}
      <p class="text-[12px] text-muted-foreground">{m.append}</p>
    </section>
  </div>
</Panel>
