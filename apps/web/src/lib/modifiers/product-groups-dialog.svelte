<script lang="ts">
// The option groups of one product, in cashier order (CORE-09). Reads the product fresh on open for its ETag;
// the whole ordered list is sent at once (`PUT /products/{id}/modifier-groups`, If-Match).
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@pos/ui/ui/dialog";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import ArrowDownIcon from "phosphor-svelte/lib/ArrowDown";
import ArrowUpIcon from "phosphor-svelte/lib/ArrowUp";
import XIcon from "phosphor-svelte/lib/X";
import { untrack } from "svelte";
import { messages } from "#lib";
import type { Product } from "../catalog/summary.js";
import { fill } from "../catalog/text.js";
import type { ModifiersApi } from "./api.js";
import { modifierProblemText } from "./errors.js";
import {
  attachable,
  attachedGroups,
  MAX_GROUPS_PER_PRODUCT,
  type ModifierGroup,
  move,
  ruleLabel,
  sameOrder,
} from "./form.js";

let {
  open = $bindable(false),
  product,
  api,
  onsaved,
}: {
  open?: boolean;
  product: Product | null;
  api: ModifiersApi;
  onsaved: (product: Product) => void;
} = $props();

const m = messages.modifiers.attach;
const c = messages.common;

let groups = $state<ModifierGroup[]>([]);
let ids = $state<string[]>([]);
let before = $state<string[]>([]);
let etag = $state<string | null>(null);
let loading = $state(false);
let saving = $state(false);
let error = $state<string | null>(null);
let pick = $state("");
let opening = 0;

const attached = $derived(attachedGroups(groups, ids));
const offer = $derived(attachable(groups, ids));
const dirty = $derived(
  !sameOrder(
    attached.map((g) => g.id),
    before,
  ),
);

async function load(target: Product) {
  const mine = ++opening;
  loading = true;
  error = null;
  pick = "";
  const [list, fresh] = await Promise.all([api.list(), api.product(target.id)]);
  if (mine !== opening) return;
  loading = false;
  if (!list.ok) {
    error = modifierProblemText(list.problem);
    return;
  }
  if (!fresh.ok) {
    error = modifierProblemText(fresh.problem);
    return;
  }
  groups = list.data.items;
  etag = fresh.etag;
  // Archived groups are not on the product any more (the server drops them); keep only the ones we can show.
  before = attachedGroups(list.data.items, fresh.data.modifier_group_ids).map((g) => g.id);
  ids = [...before];
}

$effect(() => {
  if (open && product) {
    const target = product;
    untrack(() => void load(target));
  }
});

function add() {
  if (!pick || ids.length >= MAX_GROUPS_PER_PRODUCT) return;
  ids = [...attached.map((g) => g.id), pick];
  pick = "";
}

async function save() {
  if (!product || saving) return;
  saving = true;
  error = null;
  const result = await api.setProductGroups(
    product.id,
    attached.map((g) => g.id),
    etag,
  );
  saving = false;
  if (!result.ok) {
    error = modifierProblemText(result.problem);
    return;
  }
  etag = result.etag;
  open = false;
  toast.success(m.saved);
  onsaved(result.data);
}
</script>

<Dialog bind:open>
  <DialogContent class="sm:max-w-lg">
    <DialogHeader>
      <DialogTitle>{fill(m.title, { name: product?.name ?? "" })}</DialogTitle>
      <DialogDescription>{m.lead}</DialogDescription>
    </DialogHeader>

    {#if error}
      <Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>
    {/if}

    {#if loading}
      <div class="grid gap-2" role="status" aria-label={m.loading}><Skeleton class="h-10 w-full" /><Skeleton class="h-10 w-full" /></div>
    {:else}
      {#if attached.length === 0}
        <p class="text-[14px] text-muted-foreground">{m.none}</p>
      {:else}
        <ol class="grid divide-y divide-border-2 rounded-lg border border-border" data-testid="attached-groups">
          {#each attached as group, i (group.id)}
            <li class="flex items-center gap-2 px-3 py-2">
              <span class="num w-5 text-[13px] text-muted-foreground">{i + 1}</span>
              <div class="grid min-w-0 flex-1">
                <span class="truncate text-[14px] font-medium">{group.name}</span>
                <span class="text-xs text-muted-foreground">{ruleLabel(group.min_select, group.max_select)}</span>
              </div>
              <Button size="icon-sm" variant="outline" disabled={i === 0} aria-label={fill(c.moveUp, { name: group.name })} onclick={() => (ids = move(attached.map((g) => g.id), i, -1))}><ArrowUpIcon aria-hidden="true" /></Button>
              <Button size="icon-sm" variant="outline" disabled={i === attached.length - 1} aria-label={fill(c.moveDown, { name: group.name })} onclick={() => (ids = move(attached.map((g) => g.id), i, 1))}><ArrowDownIcon aria-hidden="true" /></Button>
              <Button size="icon-sm" variant="ghost" aria-label={fill(c.remove, { name: group.name })} onclick={() => (ids = attached.filter((g) => g.id !== group.id).map((g) => g.id))}><XIcon aria-hidden="true" /></Button>
            </li>
          {/each}
        </ol>
      {/if}

      {#if groups.filter((g) => !g.archived).length === 0}
        <p class="text-[14px] text-muted-foreground">{m.noGroups} <a class="text-brand-text underline" href="/admin/produk/opsi">{m.manage}</a></p>
      {:else if ids.length >= MAX_GROUPS_PER_PRODUCT}
        <p class="text-[13px] text-muted-foreground">{fill(m.tooMany, { max: MAX_GROUPS_PER_PRODUCT })}</p>
      {:else if offer.length > 0}
        <div class="flex flex-wrap items-end gap-2">
          <select
            class="h-9 min-w-0 flex-1 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring"
            aria-label={m.add}
            bind:value={pick}
            data-testid="pick-group"
          >
            <option value="">{m.pick}</option>
            {#each offer as group (group.id)}<option value={group.id}>{group.name} · {ruleLabel(group.min_select, group.max_select)}</option>{/each}
          </select>
          <Button variant="outline" disabled={!pick} onclick={add}>{m.add}</Button>
        </div>
      {/if}
    {/if}

    <DialogFooter>
      <a class="me-auto self-center text-[13px] text-brand-text underline" href="/admin/produk/opsi">{m.manage}</a>
      <Button variant="outline" onclick={() => (open = false)}>{c.cancel}</Button>
      <Button disabled={saving || loading || !dirty} onclick={save} data-testid="save-attached">{saving ? c.saving : m.save}</Button>
    </DialogFooter>
  </DialogContent>
</Dialog>
