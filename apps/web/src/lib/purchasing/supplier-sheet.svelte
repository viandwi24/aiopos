<script lang="ts">
// Add or edit one supplier. Only the name is required; contact, address, note and the payment term may stay empty, so
// the first supplier takes one field and one tap. The id is made when the sheet opens and is the Idempotency-Key;
// after a refusal the server keeps (4xx) the next try gets a new id.
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { refusalKept } from "../api/result.js";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import { type PurchasingApi, purchasingProblemText, type Supplier } from "./api.js";

type Props = { open: boolean; supplier: Supplier | null; api: PurchasingApi; onsaved: () => void };
let { open = $bindable(), supplier, api, onsaved }: Props = $props();

const s = messages.purchasing.supplierSheet;

let name = $state("");
let contact = $state("");
let phone = $state("");
let address = $state("");
let note = $state("");
let term = $state("");
let errors = $state<Record<string, string>>({});
let formError = $state<string | null>(null);
let busy = $state(false);
let id = $state(uuidv7());
let shownFor = $state<string | null>(null);

const editing = $derived(supplier !== null);

$effect(() => {
  if (!open) {
    shownFor = null;
    return;
  }
  const key = supplier?.id ?? "new";
  if (shownFor === key) return;
  shownFor = key;
  name = supplier?.name ?? "";
  contact = supplier?.contact ?? "";
  phone = supplier?.phone ?? "";
  address = supplier?.address ?? "";
  note = supplier?.note ?? "";
  term = supplier && supplier.term_days > 0 ? String(supplier.term_days) : "";
  errors = {};
  formError = null;
  id = uuidv7();
});

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  formError = null;
  const bad: Record<string, string> = {};
  const trimmed = name.trim();
  if (trimmed === "" || [...trimmed].length > 80) bad.name = s.invalidName;
  const days = term.trim() === "" ? 0 : /^\d{1,3}$/.test(term.trim()) ? Number(term.trim()) : -1;
  if (days < 0 || days > 365) bad.term = s.invalidTerm;
  errors = bad;
  if (Object.keys(bad).length > 0) return;
  busy = true;
  const body = {
    name: trimmed,
    contact: contact.trim(),
    phone: phone.trim(),
    address: address.trim(),
    note: note.trim(),
    term_days: days,
  };
  const result = supplier ? await api.updateSupplier(supplier.id, body) : await api.createSupplier(id, body);
  busy = false;
  if (!result.ok) {
    formError = purchasingProblemText(result.problem);
    if (refusalKept(result.problem)) id = uuidv7();
    return;
  }
  toast.success(fill(s.saved, { name: trimmed }));
  open = false;
  onsaved();
}
</script>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader><SheetTitle>{editing ? s.editTitle : s.addTitle}</SheetTitle></SheetHeader>
    <form class="grid content-start gap-4 px-[22px] pb-[22px]" onsubmit={submit} novalidate data-testid="supplier-form">
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}
      <Field label={s.name} placeholder={s.namePlaceholder} error={errors.name} maxlength={80} autocomplete="off" bind:value={name} data-testid="supplier-name" />
      <Field label={s.contact} maxlength={80} autocomplete="off" bind:value={contact} />
      <Field label={s.phone} maxlength={30} inputmode="tel" autocomplete="off" bind:value={phone} />
      <Field label={s.address} maxlength={200} autocomplete="off" bind:value={address} />
      <Field label={s.term} hint={s.termHint} error={errors.term} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={term} data-testid="supplier-term" />
      <Field label={s.note} maxlength={200} autocomplete="off" bind:value={note} />
      <div class="flex justify-end gap-2">
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={busy} data-testid="supplier-submit">{busy ? messages.common.saving : s.save}</Button>
      </div>
    </form>
  </SheetContent>
</Sheet>
