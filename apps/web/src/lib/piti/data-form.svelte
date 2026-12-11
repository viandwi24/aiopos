<script lang="ts">
// Step 2: business and owner data (the verification fields of the contract). Only filled fields are sent; Piti does
// not give the saved values back, so the form starts empty and says so. The NIK goes to Piti and is not kept here.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { messages } from "#lib";
import Panel from "../ui/panel.svelte";
import Select from "../ui/select.svelte";
import type { PitiApi, Verification } from "./api.js";
import { pitiProblemText } from "./errors.js";
import { type VerificationForm, verificationBody } from "./rules.js";

let {
  api,
  verification,
  onsaved,
}: { api: PitiApi; verification: Verification | null; onsaved: (v: Verification) => void } = $props();

const m = messages.piti.data;
type Key = keyof typeof m.fields;
const GROUPS: { id: keyof typeof m.groups; fields: Key[] }[] = [
  {
    id: "owner",
    fields: ["owner_name", "owner_nik", "birth_date", "birth_place", "gender", "occupation", "id_address"],
  },
  {
    id: "business",
    fields: [
      "business_type",
      "legal_form",
      "legal_name",
      "qris_name",
      "description",
      "npwp",
      "nib",
      "monthly_volume",
      "annual_revenue",
    ],
  },
  { id: "address", fields: ["address", "city", "province", "postal_code"] },
  { id: "contact", fields: ["phone", "contact_business_phone", "contact_business_email"] },
];
const HINTS: Partial<Record<Key, string>> = { owner_nik: m.nikHint, birth_date: "1990-05-17" };

let form = $state<VerificationForm>({});
let errors = $state<Partial<Record<string, string>>>({});
let busy = $state(false);
let saved = $state(false);
let failure = $state<string | null>(null);

const company = $derived(form.business_type === "company");
const visible = (key: Key) => company || (key !== "legal_form" && key !== "legal_name");

async function save(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  const built = verificationBody(form);
  errors = built.errors;
  saved = false;
  failure = null;
  if (Object.keys(built.errors).length > 0) return;
  busy = true;
  const r = await api.saveVerification(built.body);
  busy = false;
  if (!r.ok) {
    failure = pitiProblemText(r.problem);
    return;
  }
  // What was typed leaves the page once Piti has it.
  form = {};
  saved = true;
  onsaved(r.data);
}
</script>

<Panel title={m.title} description={m.lead} testid="piti-data">
  {#if verification && verification.missing.length > 0}
    <p class="text-[13px] text-foreground-2" data-testid="piti-missing"><span class="font-medium">{m.missing}:</span> {verification.missing.join(", ")}</p>
  {/if}
  <form class="grid gap-4" onsubmit={save}>
    {#each GROUPS as g (g.id)}
      <fieldset class="grid gap-3 sm:grid-cols-2">
        <legend class="mb-1 text-[13px] font-semibold">{m.groups[g.id]}</legend>
        {#each g.fields.filter(visible) as key (key)}
          {#if key === "business_type"}
            <Select label={m.fields[key]} bind:value={form.business_type} data-testid="vf-business_type">
              <option value="">-</option>
              <option value="individual">{m.types.individual}</option>
              <option value="company">{m.types.company}</option>
            </Select>
          {:else if key === "gender"}
            <Select label={m.fields[key]} bind:value={form.gender} data-testid="vf-gender">
              <option value="">-</option>
              <option value="male">{m.genders.male}</option>
              <option value="female">{m.genders.female}</option>
            </Select>
          {:else}
            <label class="grid gap-1.5 text-[13px] font-medium">
              {m.fields[key]}
              <Input
                bind:value={form[key]}
                autocomplete="off"
                inputmode={key === "owner_nik" || key === "postal_code" ? "numeric" : undefined}
                aria-invalid={errors[key] ? true : undefined}
                data-testid={`vf-${key}`}
              />
              {#if errors[key]}
                <span class="text-xs text-destructive-text" role="alert">{errors[key]}</span>
              {:else if HINTS[key]}
                <span class="text-xs text-muted-foreground">{HINTS[key]}</span>
              {/if}
            </label>
          {/if}
        {/each}
      </fieldset>
    {/each}
    {#if errors._form}<Alert variant="destructive" role="alert"><AlertDescription>{errors._form}</AlertDescription></Alert>{/if}
    {#if failure}<Alert variant="destructive" role="alert"><AlertDescription>{failure}</AlertDescription></Alert>{/if}
    <div class="flex flex-wrap items-center gap-2">
      <Button type="submit" disabled={busy} data-testid="vf-save">{busy ? m.saving : m.save}</Button>
      {#if saved}<span class="text-[13px] text-foreground-2" role="status">{m.saved}</span>{/if}
    </div>
  </form>
</Panel>
