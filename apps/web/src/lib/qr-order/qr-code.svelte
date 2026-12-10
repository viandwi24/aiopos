<script lang="ts">
// The QR of one address as an inline SVG. Shows the address as text when it is too long to encode.
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { qrPicture } from "./qr.js";

let {
  url,
  label,
  class: klass = "",
  alt,
}: { url: string; label: string; class?: string; alt?: string } = $props();
const pic = $derived(qrPicture(url));
</script>

{#if pic}
  <svg viewBox="0 0 {pic.size} {pic.size}" class={klass} shape-rendering="crispEdges" role="img" aria-label={alt ?? fill(messages.qrOrder.admin.qrAlt, { table: label })} data-testid="qr-svg">
    <rect width={pic.size} height={pic.size} fill="#fff" />
    <path d={pic.path} fill="#000" />
  </svg>
{:else}
  <p class="break-all text-[12px]">{messages.qrOrder.admin.noQr} {url}</p>
{/if}
