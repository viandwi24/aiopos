<script lang="ts">
// Kartu member QR (PAR-23): the QR holds a random token (never the phone number) that the cashier scans to pick
// this customer. The server keeps only its hash, so the token shows once, when the card is made, and is printed
// from here. Making a card again replaces the token: the card printed before stops working.
import { Button } from "@pos/ui/ui/button";
import { toast } from "@pos/ui/ui/sonner";
import { tick } from "svelte";
import { messages } from "#lib";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "../catalog/text.js";
import QrCode from "../qr-order/qr-code.svelte";
import ConfirmDialog from "../ui/confirm-dialog.svelte";
import Panel from "../ui/panel.svelte";
import { type Customer, type CustomersApi, type MemberCard } from "./api.js";
import { customerProblemText, dayText } from "./rules.js";

let {
  api,
  customer,
  onissued,
}: { api: CustomersApi; customer: Customer; onissued: (issuedAt: string) => void } = $props();
const m = messages.customers.memberCard;

let card = $state<MemberCard | null>(null);
let busy = $state(false);
let confirmOpen = $state(false);
let error = $state<string | null>(null);

const has = $derived(Boolean(customer.member_card_issued_at) || card !== null);

async function issue() {
  if (busy) return;
  busy = true;
  error = null;
  const result = await api.issueMemberCard(customer.id);
  busy = false;
  confirmOpen = false;
  if (!result.ok) {
    error = customerProblemText(result.problem);
    return;
  }
  card = result.data;
  onissued(result.data.issued_at);
  toast.success(m.made);
}

function start() {
  if (customer.member_card_issued_at || card) confirmOpen = true;
  else void issue();
}

async function print() {
  document.body.classList.add("member-printing");
  await tick();
  window.addEventListener("afterprint", () => document.body.classList.remove("member-printing"), {
    once: true,
  });
  window.print();
}
</script>

<Panel title={m.title} description={m.lead} testid="member-card">
  <div class="grid gap-3">
    {#if customer.member_card_issued_at}
      <p class="text-[13px] text-foreground-2">{fill(m.issuedOn, { date: dayText(customer.member_card_issued_at) })}</p>
    {:else if !card}
      <p class="text-[13px] text-muted-foreground">{m.none}</p>
    {/if}
    {#if error}<p class="text-[13px] text-destructive-text" role="alert">{error}</p>{/if}
    {#if card}
      <div class="grid justify-items-center gap-2 rounded-lg border border-border bg-white p-4" data-testid="member-card-preview">
        <QrCode url={card.qr_text} label={card.name} alt={fill(m.qrAlt, { name: card.name })} class="size-40" />
        <p class="text-[14px] font-medium text-black">{card.name}</p>
      </div>
      <p class="text-xs text-muted-foreground">{m.printNow}</p>
      <div><Button onclick={print} data-testid="member-card-print">{m.print}</Button></div>
    {/if}
    <div>
      <Button variant={card ? "outline" : "default"} disabled={busy || Boolean(customer.archived_at)} onclick={start} data-testid="member-card-issue">
        {has ? m.replace : m.make}
      </Button>
    </div>
  </div>
</Panel>

<!-- What the printer gets: one card, nothing else on the page. -->
{#if card}
  <div class="member-sheet hidden" aria-hidden="true">
    <section class="member-card">
      <p class="member-biz">{session.business?.name ?? ""}</p>
      <QrCode url={card.qr_text} label={card.name} alt={fill(m.qrAlt, { name: card.name })} class="member-qr" />
      <p class="member-name">{card.name}</p>
      <p class="member-hint">{m.scanHint}</p>
    </section>
  </div>
{/if}

<ConfirmDialog
  bind:open={confirmOpen}
  title={m.replaceTitle}
  description={m.replaceDescription}
  confirmLabel={m.replaceConfirm}
  destructive
  {busy}
  {error}
  onconfirm={() => void issue()}
/>

<style>
  @media print {
    :global(body.member-printing *) {
      visibility: hidden;
    }
    :global(body.member-printing .member-sheet),
    :global(body.member-printing .member-sheet *) {
      visibility: visible;
    }
    :global(body.member-printing .member-sheet) {
      display: block;
      position: absolute;
      inset: 0 auto auto 0;
      background: #fff;
    }
    /* A bank-card sized card (85.6 x 54 mm) in the corner of the page, ready to cut out. */
    :global(.member-card) {
      width: 85.6mm;
      height: 54mm;
      box-sizing: border-box;
      display: grid;
      grid-template-columns: 38mm 1fr;
      grid-template-rows: auto 1fr auto;
      gap: 1mm 4mm;
      padding: 4mm;
      border: 0.3mm solid #000;
      color: #000;
    }
    :global(.member-biz) {
      grid-column: 1 / -1;
      font-size: 9pt;
      font-weight: 700;
    }
    :global(.member-qr) {
      grid-row: 2 / 4;
      width: 38mm;
      height: 38mm;
    }
    :global(.member-name) {
      align-self: end;
      font-size: 12pt;
      font-weight: 700;
    }
    :global(.member-hint) {
      font-size: 7pt;
    }
  }
</style>
