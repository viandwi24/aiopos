<script lang="ts">
// Product tiles (DESIGN.md 3.10, cashier): white buttons (a small thumbnail only when the product has a photo), min 76 px high, grid minmax(168px, 1fr),
// gap 8. Name 14/500, price mono 13. In the cart: orange border plus an orange count badge top right.
import { formatIDR } from "@pos/ui";
import * as Empty from "@pos/ui/ui/empty";
import { cn } from "@pos/ui/utils";
import MagnifyingGlassIcon from "phosphor-svelte/lib/MagnifyingGlass";
import PackageIcon from "phosphor-svelte/lib/Package";
import { fill, messages } from "#lib";
import type { ImageLoader } from "../../api/images";
import { WEB_BASE_URL } from "../../api/web-url";
import { formatQty } from "../cart";
import { startingPrice } from "../catalog";
import type { CatalogProduct } from "../types";
import TilePhoto from "./tile-photo.svelte";

const m = messages.kasir;

interface Props {
  products: CatalogProduct[];
  /** Quantity in the cart per product id, in thousandths. */
  inCart: ReadonlyMap<string, number>;
  /** True when the catalog has no products at all (not just no match). */
  catalogEmpty: boolean;
  query: string;
  onpick: (productId: string) => void;
  /** Reads product thumbnails (PAR-01); absent: no photos, plain tiles. */
  images?: ImageLoader | null;
}

let { products, inCart, catalogEmpty, query, onpick, images = null }: Props = $props();
</script>

{#if products.length === 0}
  <Empty.Root class="h-full" role="status">
    <Empty.Header>
      <Empty.Media variant="icon">
        {#if catalogEmpty}<PackageIcon aria-hidden="true" />{:else}<MagnifyingGlassIcon aria-hidden="true" />{/if}
      </Empty.Media>
      <Empty.Title>{catalogEmpty ? m.grid.emptyTitle : m.grid.noMatchTitle}</Empty.Title>
      <Empty.Description>{catalogEmpty ? m.grid.empty : fill(m.grid.noMatch, { query: query.trim() })}</Empty.Description>
      {#if catalogEmpty && WEB_BASE_URL}
        <a class="text-[14px] font-medium text-primary underline underline-offset-2" href={`${WEB_BASE_URL}/admin/produk`} target="_blank" rel="noreferrer" data-testid="empty-admin-link">{m.grid.emptyLink}</a>
      {/if}
    </Empty.Header>
  </Empty.Root>
{:else}
  <ul class="grid grid-cols-[repeat(auto-fill,minmax(168px,1fr))] gap-2 p-3" aria-label={m.grid.label}>
    {#each products as p (p.id)}
      {@const start = startingPrice(p)}
      {@const qty = inCart.get(p.id) ?? 0}
      <li>
        <button
          type="button"
          data-testid="product-tile"
          data-product={p.id}
          class={cn(
            "relative flex min-h-[76px] w-full flex-col items-start justify-between gap-1.5 rounded-lg border bg-card px-3 py-2.5 text-start transition-colors select-none",
            "hover:bg-muted active:bg-secondary focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
            qty > 0 ? "border-primary shadow-[inset_0_0_0_1px_var(--primary)]" : "border-border",
          )}
          onclick={() => onpick(p.id)}
        >
          <span class="flex w-full items-start gap-2">
            {#if images && p.image_file_id}<TilePhoto loader={images} fileId={p.image_file_id} />{/if}
            <span class={cn("line-clamp-2 text-[14px] leading-snug font-medium", qty > 0 && "pe-8")}>{p.name}</span>
          </span>
          <span class="num text-[13px] text-foreground-2">
            {start.from ? fill(m.grid.fromPrice, { price: formatIDR(start.price) }) : formatIDR(start.price)}
          </span>
          {#if qty > 0}
            <span
              class="num absolute end-2 top-2 grid h-[22px] min-w-[22px] place-items-center rounded-full bg-primary px-1.5 text-[12px] font-semibold text-primary-foreground"
              role="img"
              aria-label={fill(m.grid.inCart, { qty: formatQty(qty) })}
            >{formatQty(qty)}</span>
          {/if}
        </button>
      </li>
    {/each}
  </ul>
{/if}
