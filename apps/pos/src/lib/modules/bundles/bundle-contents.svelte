<script lang="ts">
// Slot cashier.line_actions: the contents of a bundle under its cart line, small and grey ("isi: 2× Kopi, 1× Roti").
// Nothing shows for an ordinary product. The component also keeps the contents in memory for the receipt.
import { fill } from "#lib";
import { getModuleHost } from "../../cashier/module-host.svelte";
import type { CartLine } from "../../cashier/types";
import "./hook";
import { bundlesMessages as m } from "./messages";
import { BUNDLE_TABLE, type BundleRow } from "./rows";
import { contentsOf, setBundles } from "./state";

let { line }: { line: CartLine } = $props();

const host = $derived(getModuleHost());
let loaded = $state(0);

$effect(() => {
  if (!host) return;
  void host.syncTick();
  void Promise.all([
    host.store.list<BundleRow>(BUNDLE_TABLE),
    host.store.list<{ id: string; product_id: string; name?: string | null }>("product_variants"),
    host.store.list<{ id: string; name: string }>("products"),
  ]).then(([bundles, variants, products]) => {
    setBundles(bundles, variants, products);
    loaded += 1;
  });
});

const items = $derived.by(() => {
  void loaded;
  return line.status === "active" ? contentsOf(line.product_id) : undefined;
});
</script>

{#if items}
  <p class="text-[12px] leading-snug text-muted-foreground" data-testid="bundle-contents">{fill(m.contents, { items })}</p>
{/if}
