<script lang="ts">
// "Tambah outlet" (CORE-03, POST /outlets): name, code, and optional address and phone. The id is made here
// (UUIDv7) and doubles as the Idempotency-Key; a refusal the server keeps under it gets a new id.
import { Field } from "@pos/ui";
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
import { messages } from "#lib";
import { refusalKept } from "../api/result.js";
import { uuidv7 } from "../ids.js";
import {
  MAX_ADDRESS,
  MAX_OUTLET_NAME,
  MAX_OUTLET_PHONE,
  outletCodeError,
  outletCodeInput,
  serverFieldErrors,
  suggestOutletCode,
} from "../onboarding/rules.js";
import type { Outlet, SettingsApi } from "./api.js";
import { settingsProblemText } from "./errors.js";

let {
  open = $bindable(false),
  api,
  oncreated,
}: { open?: boolean; api: SettingsApi; oncreated: (outlet: Outlet) => void } = $props();

const m = messages.settings.outlets.form;
const v = messages.onboarding.validation;

let id = uuidv7();
let name = $state("");
let code = $state("");
let codeTouched = $state(false);
let address = $state("");
let phone = $state("");
let errors = $state<{ name?: string; code?: string; address?: string; phone?: string }>({});
let formError = $state<string | null>(null);
let busy = $state(false);

$effect(() => {
  if (open) return;
  name = "";
  code = "";
  codeTouched = false;
  address = "";
  phone = "";
  errors = {};
  formError = null;
});

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  formError = null;
  const n = name.trim();
  errors = {
    ...(n === "" || [...n].length > MAX_OUTLET_NAME ? { name: v.outletName } : {}),
    ...(outletCodeError(code) ? { code: outletCodeError(code) } : {}),
    ...([...address].length > MAX_ADDRESS ? { address: messages.settings.validation.address } : {}),
    ...([...phone].length > MAX_OUTLET_PHONE ? { phone: messages.settings.validation.phone } : {}),
  };
  if (Object.keys(errors).length > 0) return;
  busy = true;
  const result = await api.createOutlet({
    id,
    name: n,
    code,
    ...(address.trim() ? { address: address.trim() } : {}),
    ...(phone.trim() ? { phone: phone.trim() } : {}),
  });
  busy = false;
  if (!result.ok) {
    if (refusalKept(result.problem)) id = uuidv7();
    const { fields, rest } = serverFieldErrors(result.problem, {
      name: "name",
      code: "code",
      address: "address",
      phone: "phone",
    } as const);
    errors = fields;
    formError =
      rest.length > 0 || Object.keys(fields).length === 0 ? settingsProblemText(result.problem) : null;
    return;
  }
  id = uuidv7();
  open = false;
  oncreated(result.data);
}
</script>

<Dialog bind:open>
  <DialogContent>
    <form class="grid gap-4" onsubmit={submit} novalidate>
      <DialogHeader>
        <DialogTitle>{m.title}</DialogTitle>
        <DialogDescription>{m.lead}</DialogDescription>
      </DialogHeader>
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}
      <Field
        label={m.name}
        required
        error={errors.name}
        value={name}
        oninput={(e: Event & { currentTarget: HTMLInputElement }) => {
          name = e.currentTarget.value;
          if (!codeTouched) code = suggestOutletCode(name);
        }}
      />
      <Field
        label={m.code}
        hint={m.codeHint}
        required
        error={errors.code}
        class="[&_input]:font-mono"
        maxlength={5}
        value={code}
        oninput={(e: Event & { currentTarget: HTMLInputElement }) => {
          codeTouched = true;
          code = outletCodeInput(e.currentTarget.value);
          e.currentTarget.value = code;
        }}
      />
      <Field label={`${m.address} (${m.optional})`} error={errors.address} autocomplete="street-address" bind:value={address} />
      <Field label={`${m.phone} (${m.optional})`} error={errors.phone} type="tel" autocomplete="tel" bind:value={phone} />
      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => (open = false)}>{m.cancel}</Button>
        <Button type="submit" disabled={busy}>{busy ? m.submitting : m.submit}</Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>
