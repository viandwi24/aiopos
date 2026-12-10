<script lang="ts">
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import type { CatalogApi } from "./api.js";
import { problemText } from "./errors.js";
import type { Category } from "./summary.js";

type Props = {
  open: boolean;
  categories: Category[];
  api: CatalogApi;
  onchanged: (category: Category) => void;
};

let { open = $bindable(), categories, api, onchanged }: Props = $props();

const m = messages.catalog;
const c = m.category;

let newName = $state("");
let newError = $state<string | undefined>();
let formError = $state<string | null>(null);
let busy = $state(false);
// Names being typed, by category id; absent = unchanged.
let edits = $state<Record<string, string>>({});

async function add(event: SubmitEvent) {
  event.preventDefault();
  newError = undefined;
  formError = null;
  if (newName.trim() === "") {
    newError = c.nameRequired;
    return;
  }
  busy = true;
  const result = await api.createCategory(crypto.randomUUID(), newName.trim());
  busy = false;
  if (!result.ok) {
    formError = problemText(result.problem);
    return;
  }
  onchanged(result.data);
  newName = "";
  toast.success(c.saved);
}

async function change(category: Category, body: { name?: string; archived?: boolean }) {
  formError = null;
  busy = true;
  const result = await api.updateCategory(category.id, body);
  busy = false;
  if (!result.ok) {
    formError = problemText(result.problem);
    return;
  }
  delete edits[category.id];
  onchanged(result.data);
  toast.success(c.saved);
}
</script>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader>
      <SheetTitle>{c.title}</SheetTitle>
      <SheetDescription>{c.description}</SheetDescription>
    </SheetHeader>

    <div class="grid content-start gap-4 px-[22px] pb-[22px]">
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}

      <form class="flex items-start gap-2" onsubmit={add} novalidate>
        <Field class="flex-1" label={c.name} autocomplete="off" bind:value={newName} error={newError} />
        <Button type="submit" class="mt-[26px]" disabled={busy}>{c.add}</Button>
      </form>

      {#if categories.length === 0}
        <p class="text-sm text-muted-foreground">{c.empty}</p>
      {:else}
        <ul class="grid gap-2" aria-label={c.title}>
          {#each categories as category (category.id)}
            <li class="flex items-center gap-2 rounded-lg border border-border p-2" data-testid="category-row">
              <input
                class="h-8 min-w-0 flex-1 rounded-md border border-transparent bg-transparent px-2 text-sm hover:border-input focus-visible:border-ring focus-visible:outline-none"
                aria-label={c.name}
                value={edits[category.id] ?? category.name}
                oninput={(e) => (edits[category.id] = e.currentTarget.value)}
              />
              {#if category.archived}<Badge variant="secondary">{c.archived}</Badge>{/if}
              {#if edits[category.id] !== undefined && edits[category.id].trim() !== "" && edits[category.id].trim() !== category.name}
                <Button size="sm" variant="outline" disabled={busy} onclick={() => change(category, { name: edits[category.id].trim() })}>{c.rename}</Button>
              {/if}
              <Button size="sm" variant="ghost" disabled={busy} onclick={() => change(category, { archived: !category.archived })}>
                {category.archived ? m.actions.restore : m.actions.archive}
              </Button>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  </SheetContent>
</Sheet>
