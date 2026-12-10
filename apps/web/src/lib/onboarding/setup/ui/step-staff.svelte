<script lang="ts">
// Step 5: "Saya sendiri" or "Saya dan kasir lain". A cashier is made the moment "Tambah kasir" is tapped, through the
// staff call that exists; that is why the PIN never reaches the answers. The PIN fields are masked, live only in this
// component, and are emptied as soon as the call returns.
import { cn, Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import { messages } from "#lib";
import { pinPairError } from "../../../staff/rules.js";
import type { SetupWizard } from "../state.svelte.js";

let { wizard }: { wizard: SetupWizard } = $props();
const m = messages.setupUi.staff;
const uid = $props.id();
const MAX = 3;

let name = $state("");
let pin = $state("");
let pinAgain = $state("");
let errors = $state<{ name?: string; pin?: string; again?: string }>({});

const mode = $derived(wizard.answers.staff.mode);
const created = $derived(wizard.answers.staff.created);
const full = $derived(created.length >= MAX);

async function add() {
  const bad = pinPairError("cashier", pin, pinAgain);
  errors = { name: name.trim() === "" ? m.nameRequired : undefined, ...bad };
  if (errors.name || errors.pin || errors.again) return;
  const ok = await wizard.addCashier(name, pin);
  // The PIN is dropped whether or not it worked.
  pin = "";
  pinAgain = "";
  if (ok) name = "";
}

function onkey(event: KeyboardEvent) {
  if (event.key !== "Enter") return;
  event.preventDefault();
  event.stopPropagation();
  void add();
}

function setMode(next: "solo" | "team") {
  wizard.change((a) => ({ ...a, staff: { ...a.staff, mode: next } }));
}
const radio =
  "relative flex min-h-11 cursor-pointer items-center gap-2 rounded-lg border bg-card px-3 py-2 text-[14px] has-[:focus-visible]:shadow-ring";
</script>

<div class="grid gap-4">
  <fieldset class="grid gap-2 sm:grid-cols-2">
    <legend class="sr-only">{messages.setupUi.stepTitles.staff}</legend>
    {#each ["solo", "team"] as const as value (value)}
      {@const on = mode === value}
      <label class={cn(radio, on ? "border-primary bg-brand-soft" : "border-input")}>
        <input type="radio" class="size-4 accent-[var(--primary)]" name={`${uid}-mode`} checked={on} onchange={() => setMode(value)} />
        {m[value]}
      </label>
    {/each}
  </fieldset>

  {#if created.length > 0}
    <section class="grid gap-2 rounded-xl border border-border bg-card p-4" aria-label={m.created} data-testid="staff-created">
      <h2 class="text-[15px] font-semibold">{m.created}</h2>
      <ul class="grid gap-1">
        {#each created as s (s.id)}
          <li class="flex items-center gap-2 text-[14px]"><CheckCircleIcon class="size-4 text-success-text" weight="fill" aria-hidden="true" />{s.name}</li>
        {/each}
      </ul>
      <p class="text-[13px] text-muted-foreground">{m.createdNote}</p>
    </section>
  {/if}

  {#if mode === "team"}
    {#if full}
      <p class="text-[14px] text-foreground-2" role="status">{m.max} <a class="font-medium text-primary-strong hover:text-primary-hover" href="/admin/staf">{m.manage}</a></p>
    {:else}
      <section class="grid gap-3 rounded-xl border border-border bg-card p-4" data-testid="staff-form">
        <div class="grid gap-3 sm:grid-cols-3">
          <Field touch label={m.name} maxlength={80} autocomplete="off" error={errors.name} bind:value={name} onkeydown={onkey} />
          <Field touch label={m.pin} type="password" inputmode="numeric" autocomplete="new-password" maxlength={6} error={errors.pin} bind:value={pin} onkeydown={onkey} />
          <Field touch label={m.pinAgain} type="password" inputmode="numeric" autocomplete="new-password" maxlength={6} error={errors.again} bind:value={pinAgain} onkeydown={onkey} />
        </div>
        <p class="text-[13px] text-muted-foreground">{m.roleNote}</p>
        {#if wizard.staffError}<Alert variant="destructive" role="alert"><AlertDescription>{wizard.staffError}</AlertDescription></Alert>{/if}
        <Button type="button" variant="outline" class="min-h-11 w-fit" disabled={wizard.staffBusy} onclick={add}>{wizard.staffBusy ? m.adding : m.add}</Button>
      </section>
    {/if}
  {/if}
</div>
