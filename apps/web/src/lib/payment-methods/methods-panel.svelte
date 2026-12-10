<script lang="ts">
// Payment methods tab of the settings (CORE-18, A-14): the pay-screen order (up and down), on and off, and a new
// manual method. Each change is saved at once; the server refuses switching off the last enabled method.
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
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
import PlusIcon from "phosphor-svelte/lib/Plus";
import { onMount } from "svelte";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import Panel from "../ui/panel.svelte";
import type { PaymentMethodsApi } from "./api.js";
import {
  applyOrder,
  isLastEnabled,
  MAX_METHODS,
  MAX_NAME,
  moveCode,
  nameProblem,
  ordered,
  type PaymentMethod,
  paymentMethodProblemText,
} from "./rules.js";

let { api }: { api: PaymentMethodsApi } = $props();

const m = messages.paymentMethods;
const c = messages.common;

let methods = $state<PaymentMethod[] | null>(null);
let loadError = $state<string | null>(null);
let busy = $state<string | null>(null);
let addOpen = $state(false);
let name = $state("");
let nameError = $state<string | null>(null);
let adding = $state(false);

const list = $derived(methods ? ordered(methods) : []);

async function load() {
  loadError = null;
  const result = await api.list();
  if (!result.ok) {
    loadError = paymentMethodProblemText(result.problem);
    return;
  }
  methods = result.data;
}

onMount(() => void load());

async function toggle(method: PaymentMethod, input: HTMLInputElement) {
  const enabled = input.checked;
  if (!methods || busy) {
    input.checked = !enabled;
    return;
  }
  busy = method.code;
  const result = await api.setEnabled(method.code, enabled);
  busy = null;
  if (!result.ok) {
    toast.error(paymentMethodProblemText(result.problem));
    // The switch already moved in the browser: put it back to what the server keeps.
    input.checked = !enabled;
    return;
  }
  methods = methods.map((x) => (x.code === method.code ? result.data : x));
  toast.success(fill(enabled ? m.enabledOn : m.enabledOff, { name: method.name }));
}

async function shift(method: PaymentMethod, delta: -1 | 1) {
  if (!methods || busy) return;
  const before = methods;
  const codes = moveCode(before, method.code, delta);
  methods = applyOrder(before, codes);
  busy = method.code;
  const result = await api.reorder(codes);
  busy = null;
  if (!result.ok) {
    methods = before;
    toast.error(paymentMethodProblemText(result.problem));
    return;
  }
  methods = result.data;
}

function openAdd() {
  name = "";
  nameError = null;
  addOpen = true;
}

async function add(event: SubmitEvent) {
  event.preventDefault();
  if (!methods || adding) return;
  nameError = nameProblem(name, methods);
  if (nameError) return;
  adding = true;
  const result = await api.create(name.trim());
  adding = false;
  if (!result.ok) {
    nameError = paymentMethodProblemText(result.problem);
    return;
  }
  methods = [...methods, result.data];
  addOpen = false;
  toast.success(fill(m.form.created, { name: result.data.name }));
}
</script>

<Panel title={m.title} description={m.lead} testid="payment-methods">
  {#snippet action()}
    <Button size="sm" onclick={openAdd} disabled={!methods || methods.length >= MAX_METHODS} data-testid="add-method"><PlusIcon aria-hidden="true" />{m.add}</Button>
  {/snippet}

  {#if loadError}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {loadError}
        <Button size="sm" variant="outline" onclick={load}>{c.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else if methods === null}
    <div class="grid gap-2" role="status" aria-label={m.loading}><Skeleton class="h-11 w-full" /><Skeleton class="h-11 w-full" /></div>
  {:else if list.length === 0}
    <p class="text-[14px] text-muted-foreground">{m.empty}</p>
  {:else}
    <ol class="divide-y divide-border-2 rounded-lg border border-border">
      {#each list as method, i (method.code)}
        {@const last = method.enabled && isLastEnabled(list, method.code)}
        <li class="flex flex-wrap items-center gap-3 px-3 py-2.5" data-testid="method-row">
          <span class="num w-5 text-[13px] text-muted-foreground">{i + 1}</span>
          <div class="grid min-w-0 flex-1 gap-0.5">
            <span class="text-[14px] font-medium {method.enabled ? '' : 'text-muted-foreground'}">{method.name}</span>
            <span class="flex items-center gap-2 text-xs text-muted-foreground">
              <Badge variant="secondary">{m.kinds[method.kind]}</Badge>
              <span class="font-mono">{method.code}</span>
            </span>
          </div>
          <label class="flex items-center gap-2 text-[13px]" title={last ? m.errors.payment_method_last_enabled : undefined}>
            <span class="sr-only">{method.name}:</span>{m.enabled}
            <span class="relative inline-flex shrink-0">
              <input
                type="checkbox"
                role="switch"
                class="peer h-5 w-9 cursor-pointer appearance-none rounded-full bg-input transition-colors checked:bg-primary focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:cursor-not-allowed disabled:opacity-50"
                checked={method.enabled}
                disabled={busy !== null || last}
                onchange={(e) => toggle(method, e.currentTarget)}
                data-testid={`toggle-${method.code}`}
              />
              <span class="pointer-events-none absolute top-0.5 left-0.5 size-4 rounded-full bg-white shadow-selected transition-transform peer-checked:translate-x-4" aria-hidden="true"></span>
            </span>
          </label>
          <div class="flex gap-1">
            <Button size="icon-sm" variant="outline" disabled={busy !== null || i === 0} aria-label={fill(m.up, { name: method.name })} onclick={() => shift(method, -1)}><ArrowUpIcon aria-hidden="true" /></Button>
            <Button size="icon-sm" variant="outline" disabled={busy !== null || i === list.length - 1} aria-label={fill(m.down, { name: method.name })} onclick={() => shift(method, 1)}><ArrowDownIcon aria-hidden="true" /></Button>
          </div>
        </li>
      {/each}
    </ol>
    <p class="text-[13px] text-muted-foreground">{fill(m.limitNote, { max: MAX_METHODS })}</p>
  {/if}
</Panel>

<Dialog bind:open={addOpen}>
  <DialogContent>
    <form class="grid gap-4" onsubmit={add} novalidate>
      <DialogHeader>
        <DialogTitle>{m.form.title}</DialogTitle>
        <DialogDescription>{m.form.lead}</DialogDescription>
      </DialogHeader>
      <Field label={m.form.name} required placeholder={m.form.placeholder} maxlength={MAX_NAME} autocomplete="off" bind:value={name} error={nameError ?? undefined} data-testid="method-name" />
      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => (addOpen = false)}>{m.form.cancel}</Button>
        <Button type="submit" disabled={adding}>{adding ? m.form.saving : m.form.save}</Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>
