<script lang="ts">
// The link page of a shop ("Linkpintar"-style): a title, a bio and the owner's buttons. Clicks are only counted.
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { messages } from "#lib";
import type { ShopLinks } from "#lib/storefront/api.js";
import type { PageProps } from "./$types";

let { data }: PageProps = $props();
const m = messages.storefront.links;
const ms = messages.storefront.shop;

let page = $state<ShopLinks | null>(null);
let failed = $state(false);
$effect(() => {
  let live = true;
  data.result.then((r) => {
    if (!live) return;
    if (r.ok) page = r.data;
    else failed = true;
  });
  return () => {
    live = false;
  };
});

function open(id: string) {
  void data.api.click(data.slug, id);
}
</script>

<svelte:head><title>{page?.title ?? m.title}</title></svelte:head>

{#if failed}
  <p class="py-10 text-center text-foreground-2" data-testid="links-error">{ms.notFound}</p>
{:else if !page}
  <Skeleton class="h-40 w-full" />
{:else}
  <main class="grid gap-5 py-6 text-center" data-testid="links-page">
    <h1 class="text-[26px] font-medium tracking-[-0.6px]">{page.title}</h1>
    {#if page.bio}<p class="text-[14px] text-foreground-2">{page.bio}</p>{/if}
    <ul class="grid gap-3">
      {#if page.shop}
        <li><Button class="h-[52px] w-full" href={`/toko/${page.slug}`} data-testid="links-shop">{m.visitShop}</Button></li>
      {/if}
      {#each page.links as l (l.id)}
        <li>
          <Button variant="outline" class="h-[52px] w-full" href={l.url} target="_blank" rel="noopener noreferrer nofollow" onclick={() => open(l.id)}>{l.label}</Button>
        </li>
      {/each}
      {#if !page.shop && page.links.length === 0}<li class="text-foreground-2">{m.empty}</li>{/if}
    </ul>
  </main>
{/if}
