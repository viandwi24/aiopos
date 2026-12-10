<script lang="ts">
import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { fill, messages } from "#lib";
import type { CatalogProduct } from "../types";

const m = messages.kasir.variants;

interface Props {
  product: CatalogProduct | null;
  onpick: (productId: string, variantId: string) => void;
  onclose: () => void;
}

let { product, onpick, onclose }: Props = $props();
</script>

<Dialog.Root open={product !== null} onOpenChange={(o) => !o && onclose()}>
  <Dialog.Content>
    {#if product}
      <Dialog.Header>
        <Dialog.Title>{fill(m.title, { name: product.name })}</Dialog.Title>
        <Dialog.Description>{m.description}</Dialog.Description>
      </Dialog.Header>
      <ul class="grid gap-2">
        {#each product.variants as v (v.id)}
          <li>
            <Button variant="outline" class="h-[56px] w-full justify-between px-4 text-[15px]" data-testid="variant-option" onclick={() => onpick(product.id, v.id)}>
              <span>{v.name || product.name}</span>
              <span class="num">{formatIDR(v.price)}</span>
            </Button>
          </li>
        {/each}
      </ul>
      <Dialog.Footer>
        <Button variant="ghost" class="h-[48px]" onclick={onclose}>{m.cancel}</Button>
      </Dialog.Footer>
    {/if}
  </Dialog.Content>
</Dialog.Root>
