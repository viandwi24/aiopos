<script lang="ts">
// The digital receipt after payment (CORE-22, US-083): "Kirim struk" opens WhatsApp on this device with the link
// (wa.me, no paid API, Q4) and "Salin tautan" copies it. The number comes from the customer or is typed here; a
// typed number is not kept (receipts.md rule 3: only with "Simpan sebagai pelanggan").
import { receiptShareText, receiptUrl, whatsappShareUrl } from "@pos/contracts";
import { Button } from "@pos/ui/ui/button";
import CopyIcon from "phosphor-svelte/lib/Copy";
import WhatsappLogoIcon from "phosphor-svelte/lib/WhatsappLogo";
import { messages } from "#lib";

const m = messages.kasir.share;

interface Props {
  token: string;
  number: string;
  businessName: string;
  webBase: string;
  phone?: string | null;
  online?: boolean;
  /**
   * "Simpan sebagai pelanggan" (receipts.md rule 3): offered after sending to a typed number when the sale has no
   * customer. Answers an error text, or null when saved.
   */
  onsave?: (name: string, phone: string) => Promise<string | null>;
}

let { token, number, businessName, webBase, phone = null, online = true, onsave }: Props = $props();

let to = $state("");
let copied = $state<"" | "ok" | "failed">("");
let sent = $state(false);
let name = $state("");
let saveState = $state<"" | "busy" | "saved">("");
let saveError = $state<string | null>(null);

$effect(() => {
  void token;
  to = phone ?? "";
  copied = "";
  sent = false;
  name = "";
  saveState = "";
  saveError = null;
});

const canSave = $derived(onsave !== undefined && !phone && sent && to.replace(/\D/g, "").length >= 8);

async function save() {
  if (!onsave || saveState !== "") return;
  saveState = "busy";
  saveError = await onsave(name, to);
  saveState = saveError ? "" : "saved";
}

const url = $derived(receiptUrl(webBase, token));
const text = $derived(receiptShareText({ businessName, number, url }));

function send() {
  window.open(whatsappShareUrl(to, text), "_blank", "noopener");
  sent = true;
}

async function copy() {
  try {
    await navigator.clipboard.writeText(url);
    copied = "ok";
  } catch {
    copied = "failed";
  }
}
</script>

<section class="grid gap-2 rounded-lg border border-border p-3" aria-label={m.title} data-testid="receipt-share">
  <h3 class="text-[13px] font-medium text-foreground-2">{m.title}</h3>
  <label class="grid gap-1">
    <span class="sr-only">{m.phone}</span>
    <input type="tel" inputmode="tel" class="h-[48px] rounded-md border border-input bg-card px-3 text-[15px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-ring" placeholder={m.phonePlaceholder} aria-label={m.phone} data-no-scan data-testid="share-phone" bind:value={to} />
  </label>
  <div class="grid grid-cols-2 gap-2">
    <Button class="h-[48px]" data-testid="share-whatsapp" onclick={send}><WhatsappLogoIcon aria-hidden="true" class="size-5" />{m.send}</Button>
    <Button variant="outline" class="h-[48px]" data-testid="share-copy" onclick={copy}><CopyIcon aria-hidden="true" class="size-5" />{m.copy}</Button>
  </div>
  <input readonly class="num h-[36px] truncate rounded-md border border-border bg-surface-sunken px-2 text-[12px] text-foreground-2" value={url} aria-label={m.copy} data-testid="share-url" />
  {#if copied === "ok"}<p class="text-[13px] text-success-text" role="status">{m.copied}</p>{/if}
  {#if copied === "failed"}<p class="text-[13px] text-destructive-text" role="alert">{m.copyFailed}</p>{/if}
  {#if saveState === "saved"}
    <p class="text-[13px] text-success-text" role="status" data-testid="share-saved">{m.saved}</p>
  {:else if canSave}
    <div class="grid gap-2 border-t border-dashed border-input pt-2" data-testid="share-save">
      <p class="text-[12px] text-foreground-2">{messages.kasir.customers.consent}</p>
      <div class="flex gap-2">
        <input class="h-[48px] min-w-0 flex-1 rounded-md border border-input bg-card px-3 text-[15px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-ring" placeholder={messages.kasir.customers.namePlaceholder} aria-label={messages.kasir.customers.name} maxlength={100} data-no-scan data-testid="share-save-name" bind:value={name} />
        <Button variant="outline" class="h-[48px]" disabled={saveState === "busy"} data-testid="share-save-button" onclick={save}>{m.saveCustomer}</Button>
      </div>
      {#if saveError}<p class="text-[13px] text-destructive-text" role="alert">{saveError}</p>{/if}
    </div>
  {/if}
  {#if !online}<p class="text-[12px] text-foreground-2">{m.offline}</p>{/if}
</section>
