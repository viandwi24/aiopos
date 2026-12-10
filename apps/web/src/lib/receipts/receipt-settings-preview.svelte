<script lang="ts">
// Live preview of the receipt settings (CORE-21 criterion 1): the same picture the cashier prints, redrawn on every
// switch or keystroke. Logo and QR are drawn as marks around it; paper width is a local view choice only.
import { ReceiptPreview } from "@pos/ui";
import QrCodeIcon from "phosphor-svelte/lib/QrCode";
import { messages } from "#lib";
import Panel from "#lib/ui/panel.svelte";
import type { FilesApi } from "../files/api.js";
import FileImage from "../files/file-image.svelte";
import { type ReceiptOptions, sampleReceipt } from "./view.js";

type Props = {
  options: ReceiptOptions;
  businessName: string;
  outletName?: string;
  address?: string | null;
  /** The business logo (PAR-01); without one the dashed initials mark stands in. */
  files?: FilesApi;
  logoFileId?: string | null;
};

let { options, businessName, outletName, address, files, logoFileId }: Props = $props();
const t = messages.receipts.preview;
let paper = $state<58 | 80>(58);
const data = $derived(sampleReceipt(options, { businessName, outletName, address }));
const initials = $derived(
  businessName
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((w) => w[0]?.toUpperCase() ?? "")
    .join("") || "—",
);
</script>

<Panel title={t.title} description={t.lead}>
  <div class="grid gap-3" data-testid="receipt-settings-preview">
    <div class="flex items-center gap-2 text-[13px]" role="radiogroup" aria-label={t.paper}>
      <span class="text-muted-foreground">{t.paper}</span>
      {#each [58, 80] as const as width (width)}
        <button
          type="button"
          role="radio"
          aria-checked={paper === width}
          class="rounded-md border px-2.5 py-1 {paper === width ? 'border-primary bg-secondary font-medium' : 'border-input text-foreground-2'}"
          onclick={() => (paper = width)}>{width === 58 ? t.paper58 : t.paper80}</button
        >
      {/each}
    </div>
    <div class="grid justify-items-center gap-2 overflow-x-auto rounded-lg bg-secondary/50 p-4">
      {#if options.receipt_show_logo && files && logoFileId}
        <FileImage api={files} fileId={logoFileId} alt={messages.files.logo.alt} class="size-11 object-contain" />
      {:else if options.receipt_show_logo}
        <span
          class="grid size-11 place-items-center rounded-md border border-dashed border-input bg-card text-[15px] font-semibold"
          title={t.logoHint}
          data-testid="preview-logo">{initials}</span
        >
      {/if}
      <ReceiptPreview {data} {paper} />
      {#if options.receipt_show_qr}
        <span class="grid justify-items-center gap-1 text-[12px] text-muted-foreground" data-testid="preview-qr">
          <QrCodeIcon class="size-14 text-foreground" aria-hidden="true" />
          {t.qr}
        </span>
      {/if}
    </div>
    <p class="text-xs text-muted-foreground">{t.paperHint}</p>
  </div>
</Panel>
