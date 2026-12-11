<script lang="ts">
// Step 4: the payout account. The number is sent to Piti and cleared from the field at once; what is shown after is
// the masked copy (Piti masks it, `maskAccount` makes sure). Name must match the KTP or the company name.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { AuthApi } from "../auth/api.js";
import { Reauth } from "../auth/reauth.svelte.js";
import ReauthDialog from "../auth/reauth-dialog.svelte";
import Panel from "../ui/panel.svelte";
import type { PitiApi, Verification } from "./api.js";
import { pitiProblemText } from "./errors.js";
import { cleanBank, cleanNumber, maskAccount, payoutError } from "./rules.js";

let {
  api,
  verification,
  onsaved,
}: { api: PitiApi; verification: Verification | null; onsaved: (v: Verification) => void } = $props();

const m = messages.piti.payout;
const reauth = new Reauth(new AuthApi(makeApiClient()));
let bank = $state("");
let number = $state("");
let holder = $state("");
let busy = $state(false);
let error = $state<string | null>(null);
let saved = $state(false);
const current = $derived(verification?.payout_account ?? null);

async function save(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  saved = false;
  error = payoutError(bank, number, holder);
  if (error !== null) return;
  busy = true;
  const body = { bank: cleanBank(bank), account_number: cleanNumber(number), holder_name: holder.trim() };
  // Changing the payout account is sensitive: on 403 `reauth_required` ask for the password, then send the same body once more.
  let r = await api.savePayout(body);
  if (!r.ok && r.problem.code === "reauth_required" && (await reauth.ask())) r = await api.savePayout(body);
  busy = false;
  if (!r.ok) {
    // Giving up on the password prompt is not an error to show.
    error = r.problem.code === "reauth_required" ? null : pitiProblemText(r.problem);
    return;
  }
  number = "";
  saved = true;
  onsaved(r.data);
}
</script>

<Panel title={m.title} description={m.lead} testid="piti-payout">
  {#if current}
    <div class="grid gap-0.5 rounded-lg border border-border bg-muted p-3 text-[13px]" data-testid="payout-current">
      <p class="font-medium">{m.current}</p>
      <p>{current.bank_name || (current.bank ?? "").toUpperCase()} <span class="num" data-testid="payout-masked">{maskAccount(current.account_number ?? "")}</span></p>
      <p>{current.holder_name} · {m.statusLabel[current.status ?? ""] ?? current.status}</p>
    </div>
  {/if}
  <form class="grid gap-3 sm:grid-cols-3" onsubmit={save} autocomplete="off">
    <label class="grid gap-1.5 text-[13px] font-medium">
      {m.bank}
      <Input bind:value={bank} list="piti-banks" autocomplete="off" data-testid="po-bank" />
      <datalist id="piti-banks"><option value="bca"></option><option value="bni"></option><option value="bri"></option><option value="mandiri"></option></datalist>
      <span class="text-xs font-normal text-muted-foreground">{m.bankHint}</span>
    </label>
    <label class="grid gap-1.5 text-[13px] font-medium">
      {m.number}
      <Input bind:value={number} inputmode="numeric" autocomplete="off" data-testid="po-number" />
    </label>
    <label class="grid gap-1.5 text-[13px] font-medium">
      {m.holder}
      <Input bind:value={holder} autocomplete="off" data-testid="po-holder" />
    </label>
    <p class="text-xs text-muted-foreground sm:col-span-3">{m.numberKept}</p>
    {#if error}<div class="sm:col-span-3"><Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert></div>{/if}
    <div class="flex flex-wrap items-center gap-2 sm:col-span-3">
      <Button type="submit" disabled={busy} data-testid="po-save">{busy ? m.saving : m.save}</Button>
      {#if saved}<span class="text-[13px] text-foreground-2" role="status">{m.saved}</span>{/if}
    </div>
  </form>
</Panel>
<ReauthDialog {reauth} lead={m.reauthLead} />
