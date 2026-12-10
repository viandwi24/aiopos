<script lang="ts">
// "Pengaturan pembelian" (PAR-13): the cost method of the business, last purchase price or moving average (decision
// Q19: FIFO and LIFO are not built). The shape copies the settings of Kasir Pintar: two choices, each with its rule
// and a worked example. Changing it rewrites no history; the server says so in the lead.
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
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { type CostMethod, type PurchasingApi, purchasingProblemText } from "./api.js";

type Props = { open: boolean; api: PurchasingApi; onsaved?: (method: CostMethod) => void };
let { open = $bindable(false), api, onsaved }: Props = $props();

const s = messages.purchasing.settings;

let method = $state<CostMethod>("last");
let error = $state<string | null>(null);
let saving = $state(false);
let loading = $state(false);
let shown = $state(false);

$effect(() => {
  if (!open) {
    shown = false;
    return;
  }
  if (shown) return;
  shown = true;
  error = null;
  loading = true;
  void api.settings().then((r) => {
    loading = false;
    if (r.ok) method = r.data.cost_method;
    else error = s.loadFailed;
  });
});

async function save() {
  if (saving) return;
  error = null;
  saving = true;
  const r = await api.saveSettings({ cost_method: method });
  saving = false;
  if (r.ok) {
    open = false;
    toast.success(s.saved);
    onsaved?.(r.data.cost_method);
    return;
  }
  error = purchasingProblemText(r.problem);
}

const choices = [
  { value: "last" as const, label: s.last, hint: s.lastHint },
  { value: "average" as const, label: s.average, hint: s.averageHint },
];
</script>

<Dialog bind:open>
  <DialogContent class="sm:max-w-lg">
    <DialogHeader>
      <DialogTitle>{s.title}</DialogTitle>
      <DialogDescription>{s.lead}</DialogDescription>
    </DialogHeader>
    <form
      class="grid gap-4"
      onsubmit={(e) => {
        e.preventDefault();
        void save();
      }}
      novalidate
      data-testid="purchasing-settings-form"
    >
      {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
      <fieldset class="grid gap-2" disabled={loading}>
        <legend class="mb-1 text-[13px] font-medium">{s.method}</legend>
        {#each choices as c (c.value)}
          <label class="flex items-start gap-2.5 rounded-lg border border-border p-3 text-[13.5px] has-[:checked]:border-primary">
            <input type="radio" name="cost-method" class="mt-1" value={c.value} bind:group={method} data-testid={`cost-method-${c.value}`} />
            <span class="grid gap-0.5">
              <span class="font-medium">{c.label}</span>
              <span class="text-xs text-muted-foreground">{c.hint}</span>
            </span>
          </label>
        {/each}
      </fieldset>
      {#if method === "average"}<p class="rounded-lg bg-surface-sunken p-3 text-[13px] text-foreground-2">{s.example}</p>{/if}
      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={saving || loading} data-testid="purchasing-settings-save">{saving ? s.saving : s.save}</Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>
