<script lang="ts">
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import { untrack } from "svelte";
import { messages } from "#lib";
import { refusalKept } from "../api/result.js";
import { fill } from "../catalog/text.js";
import type { Person } from "./api.js";
import { staffProblemText } from "./errors.js";
import {
  buildCreate,
  buildUpdate,
  emptyForm,
  type FormErrors,
  formOf,
  GIVABLE_ROLES,
  hasErrors,
  needsNewPin,
  pinHint,
  type StaffForm,
  validate,
} from "./rules.js";
import type { StaffStore } from "./staff.svelte.js";

type Props = {
  open: boolean;
  /** The person being changed; null adds a new one. */
  person: Person | null;
  store: StaffStore;
  onsaved: (person: Person) => void;
};

let { open = $bindable(), person, store, onsaved }: Props = $props();

const m = messages.staff;
const f = m.form;
const selectClass =
  "h-9 w-full rounded-md border border-input bg-card px-3 text-sm text-foreground outline-none focus-visible:border-ring focus-visible:shadow-ring";

let form = $state<StaffForm>(emptyForm());
let errors = $state<FormErrors>({});
let formError = $state<string | null>(null);
let saving = $state(false);
// Made when the sheet opens: a retry after a dropped connection (or a 5xx) is the same request, so it keeps the id.
// After a refusal the server kept (PIN taken, wrong length, ...) the next Save is a different request: new id.
let newId = "";

const editing = $derived(person !== null);
// Adding always needs a PIN; changing only when the new role or a missing PIN makes the server ask for one.
const pinFields = $derived(person === null ? true : needsNewPin(person, form.role));
const roleLabels = m.roles;

function reset() {
  form = person ? formOf(person) : emptyForm();
  errors = {};
  formError = null;
  saving = false;
  newId = crypto.randomUUID();
}

$effect(() => {
  if (open) untrack(reset);
});

function toggleOutlet(id: string, on: boolean) {
  form.outletIds = on ? [...form.outletIds, id] : form.outletIds.filter((x) => x !== id);
}

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (saving) return;
  formError = null;
  errors = validate(form, pinFields);
  if (hasErrors(errors)) return;

  saving = true;
  let result: Awaited<ReturnType<StaffStore["create"]>>;
  if (person) {
    const body = buildUpdate(person, form, pinFields);
    if (Object.keys(body).length === 0) {
      saving = false;
      open = false;
      return;
    }
    result = await store.update(person.id, body);
  } else {
    result = await store.create(buildCreate(newId, form));
  }
  saving = false;
  if (!result.ok) {
    if (!person && refusalKept(result.problem)) newId = crypto.randomUUID();
    formError = staffProblemText(result.problem);
    return;
  }
  open = false;
  toast.success(f.saved);
  onsaved(result.data);
}
</script>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader>
      <SheetTitle>{person ? fill(f.editTitle, { name: person.display_name }) : f.addTitle}</SheetTitle>
      <SheetDescription>{editing ? f.editLead : f.addLead}</SheetDescription>
    </SheetHeader>

    <form class="grid content-start gap-4 px-[22px]" onsubmit={submit} novalidate>
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}

      <Field label={f.name} required autocomplete="off" bind:value={form.name} error={errors.name} />

      <div class="grid gap-1.5">
        <label for="staff-role" class="text-[13px] font-medium text-foreground">{f.role}</label>
        {#if person?.role === "owner"}
          <p id="staff-role" class="text-sm">{f.ownerRole}</p>
        {:else}
          <select id="staff-role" class={selectClass} bind:value={form.role}>
            {#each GIVABLE_ROLES as role (role)}
              <option value={role}>{roleLabels[role]}</option>
            {/each}
          </select>
        {/if}
      </div>

      {#if pinFields}
        <Field
          label={editing ? f.pinNew : f.pin}
          required
          type="password"
          inputmode="numeric"
          autocomplete="new-password"
          maxlength={6}
          hint={editing && !errors.pin ? f.pinNeeded : pinHint(form.role)}
          bind:value={form.pin}
          error={errors.pin}
        />
        <Field
          label={f.pinConfirm}
          required
          type="password"
          inputmode="numeric"
          autocomplete="new-password"
          maxlength={6}
          bind:value={form.pinAgain}
          error={errors.pinAgain}
        />
      {/if}

      {#if !person || person.role !== "owner"}
        <Field
          label={f.discountLimit}
          inputmode="decimal"
          autocomplete="off"
          class="[&_input]:font-mono sm:max-w-[200px]"
          hint={!person ? f.discountLimitNew : form.role !== person.role ? f.discountLimitRole : f.discountLimitHint}
          bind:value={form.discountLimit}
          error={errors.discountLimit}
          data-testid="discount-limit"
        />
      {/if}

      <fieldset class="grid gap-2">
        <legend class="mb-1 text-[13px] font-medium text-foreground">{f.outlets}</legend>
        <label class="flex items-center gap-2 text-sm">
          <input type="checkbox" bind:checked={form.allOutlets} />{f.outletsAll}
        </label>
        {#if !form.allOutlets}
          <div class="grid gap-2 rounded-lg border border-border p-3" role="group" aria-label={f.outletsPick}>
            {#if store.outletsError}
              <p class="text-sm text-destructive-text">{store.outletsError}</p>
            {:else if store.outlets.length === 0}
              <p class="text-sm text-muted-foreground">{f.loadingOutlets}</p>
            {/if}
            {#each store.outlets as outlet (outlet.id)}
              <label class="flex items-center gap-2 text-sm">
                <input
                  type="checkbox"
                  checked={form.outletIds.includes(outlet.id)}
                  onchange={(event) => toggleOutlet(outlet.id, event.currentTarget.checked)}
                />{outlet.name}
              </label>
            {/each}
          </div>
          {#if errors.outlets}<p class="text-xs text-destructive-text" role="alert">{errors.outlets}</p>{/if}
        {/if}
      </fieldset>

      <SheetFooter class="px-0 pb-[22px]">
        <Button type="button" variant="outline" onclick={() => (open = false)}>{f.cancel}</Button>
        <Button type="submit" disabled={saving}>{saving ? f.saving : f.save}</Button>
      </SheetFooter>
    </form>
  </SheetContent>
</Sheet>
