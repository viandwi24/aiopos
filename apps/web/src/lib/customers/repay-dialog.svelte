<script lang="ts">
// Record a kasbon repayment from the back office (CORE-20 rule 3): method (cash or a manual method), amount up to
// what is still owed, optional reference. Cash recorded here goes to no shift drawer (the server says so too).
import { Field, formatIDR } from "@pos/ui";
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
import { untrack } from "svelte";
import { messages } from "#lib";
import { refusalKept } from "../api/result.js";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import type { CustomersApi, Receivable } from "./api.js";
import {
  customerProblemText,
  hasErrors,
  MAX_REFERENCE,
  type RepayErrors,
  type RepayForm,
  repayBody,
  validateRepay,
} from "./rules.js";

let {
  open = $bindable(false),
  receivable,
  methods,
  api,
  onsaved,
}: {
  open?: boolean;
  receivable: Receivable;
  /** Methods that may take a repayment, already narrowed (`repayMethods`). */
  methods: readonly { code: string; name: string }[];
  api: CustomersApi;
  onsaved: (receivable: Receivable) => void;
} = $props();

const m = messages.customers.repay;

let form = $state<RepayForm>({ method: "", amount: "", reference: "" });
let errors = $state<RepayErrors>({});
let formError = $state<string | null>(null);
let saving = $state(false);
let paymentId = "";

function reset() {
  form = { method: methods[0]?.code ?? "", amount: "", reference: "" };
  errors = {};
  formError = null;
  saving = false;
  paymentId = uuidv7();
}

$effect(() => {
  if (open) untrack(reset);
});

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (saving) return;
  formError = null;
  errors = validateRepay(form, receivable.outstanding);
  if (hasErrors(errors)) return;
  saving = true;
  const result = await api.repay(receivable.id, repayBody(paymentId, form));
  saving = false;
  if (!result.ok) {
    if (refusalKept(result.problem)) paymentId = uuidv7();
    formError = customerProblemText(result.problem);
    return;
  }
  open = false;
  toast.success(m.saved);
  onsaved(result.data);
}

const selectClass =
  "h-9 w-full rounded-md border border-input bg-card px-3 text-sm text-foreground outline-none focus-visible:border-ring focus-visible:shadow-ring";
</script>

<Dialog bind:open>
  <DialogContent>
    <DialogHeader>
      <DialogTitle>{m.title}</DialogTitle>
      <DialogDescription>{fill(m.lead, { amount: formatIDR(receivable.outstanding) })}</DialogDescription>
    </DialogHeader>
    <form class="grid gap-4" onsubmit={submit} novalidate data-testid="repay-form">
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}
      <div class="grid gap-1.5">
        <label for="repay-method" class="text-[13px] font-medium text-foreground">{m.method}</label>
        <select id="repay-method" class={selectClass} bind:value={form.method}>
          {#each methods as method (method.code)}<option value={method.code}>{method.name}</option>{/each}
        </select>
        {#if errors.method}<p class="text-[13px] text-destructive-text">{errors.method}</p>{/if}
      </div>
      <div class="grid gap-1.5">
        <Field
          label={m.amount}
          required
          inputmode="numeric"
          autocomplete="off"
          bind:value={form.amount}
          error={errors.amount ? fill(errors.amount, { amount: formatIDR(receivable.outstanding) }) : undefined}
          class="[&_input]:font-mono"
        />
        <Button
          type="button"
          size="sm"
          variant="outline"
          class="justify-self-start"
          onclick={() => (form.amount = String(receivable.outstanding))}
        >
          {m.full} · {formatIDR(receivable.outstanding)}
        </Button>
      </div>
      <Field
        label={m.reference}
        autocomplete="off"
        maxlength={MAX_REFERENCE}
        hint={m.referenceHint}
        bind:value={form.reference}
        error={errors.reference}
      />
      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={saving}>{saving ? messages.common.saving : m.submit}</Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>
