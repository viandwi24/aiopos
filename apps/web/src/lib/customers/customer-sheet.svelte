<script lang="ts">
// Add or change one customer (CORE-30): name, phone, note and kasbon limit. Only changed fields are sent; the
// limit field is locked for a role without `receivable.over_limit` (the server answers 403 anyway).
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
import { uuidv7 } from "../ids.js";
import type { Customer, CustomersApi } from "./api.js";
import {
  buildCreate,
  buildPatch,
  type CustomerForm,
  customerProblemText,
  emptyForm,
  type FormErrors,
  formOf,
  hasErrors,
  MAX_NOTE,
  validate,
} from "./rules.js";

let {
  open = $bindable(false),
  customer,
  api,
  mayLimit,
  onsaved,
}: {
  open?: boolean;
  /** Null adds a new customer. */
  customer: Customer | null;
  api: CustomersApi;
  mayLimit: boolean;
  onsaved: (customer: Customer) => void;
} = $props();

const m = messages.customers;
const f = m.form;

let form = $state<CustomerForm>(emptyForm());
let errors = $state<FormErrors>({});
let formError = $state<string | null>(null);
let saving = $state(false);
// Made when the sheet opens; a retry after a dropped connection resends the same id, a kept refusal makes a new one.
let newId = "";

function reset() {
  form = customer ? formOf(customer) : emptyForm();
  errors = {};
  formError = null;
  saving = false;
  newId = uuidv7();
}

$effect(() => {
  if (open) untrack(reset);
});

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (saving) return;
  formError = null;
  errors = validate(form);
  if (hasErrors(errors)) return;
  saving = true;
  let result: Awaited<ReturnType<CustomersApi["create"]>>;
  if (customer) {
    const body = buildPatch(customer, form, mayLimit);
    if (Object.keys(body).length === 0) {
      saving = false;
      open = false;
      return;
    }
    result = await api.update(customer.id, body);
  } else {
    result = await api.create(buildCreate(newId, form, mayLimit));
  }
  saving = false;
  if (!result.ok) {
    if (!customer && refusalKept(result.problem)) newId = uuidv7();
    if (result.problem.code === "customer_phone_taken") errors = { phone: m.errors.customer_phone_taken };
    else formError = customerProblemText(result.problem);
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
      <SheetTitle>{customer ? fill(f.editTitle, { name: customer.name }) : f.addTitle}</SheetTitle>
      <SheetDescription>{customer ? f.editLead : f.addLead}</SheetDescription>
    </SheetHeader>
    <form class="grid content-start gap-4 px-[22px]" onsubmit={submit} novalidate data-testid="customer-form">
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}
      <Field label={f.name} required autocomplete="off" maxlength={100} bind:value={form.name} error={errors.name} />
      <Field
        label={f.phone}
        type="tel"
        inputmode="tel"
        autocomplete="off"
        maxlength={32}
        hint={f.phoneHint}
        bind:value={form.phone}
        error={errors.phone}
        class="[&_input]:font-mono"
      />
      <div class="grid gap-1.5">
        <label for="customer-note" class="text-[13px] font-medium text-foreground">{f.note}</label>
        <textarea
          id="customer-note"
          rows="3"
          maxlength={MAX_NOTE}
          class="min-h-16 w-full rounded-md border border-input bg-card px-3 py-2 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring"
          aria-invalid={errors.note ? "true" : undefined}
          bind:value={form.note}
        ></textarea>
        {#if errors.note}<p class="text-[13px] text-destructive-text">{errors.note}</p>{/if}
      </div>
      <Field
        label={f.limit}
        inputmode="numeric"
        autocomplete="off"
        disabled={!mayLimit}
        hint={mayLimit ? f.limitHint : f.limitLocked}
        bind:value={form.limit}
        error={errors.limit}
        class="[&_input]:font-mono"
      />
      <SheetFooter class="px-0 pb-[22px]">
        <Button variant="outline" type="button" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={saving}>{saving ? messages.common.saving : messages.common.save}</Button>
      </SheetFooter>
    </form>
  </SheetContent>
</Sheet>
