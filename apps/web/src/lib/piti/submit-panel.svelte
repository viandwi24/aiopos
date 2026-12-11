<script lang="ts">
// Steps 5 and 6: send the verification to Piti, then (after approval) ask Piti to email the one-use signing link to the
// signer. The server never sees the link, so there is nothing to open here: the owner opens the email.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { dateTimeIn } from "../time.js";
import Panel from "../ui/panel.svelte";
import type { Agreement, Merchant, PitiApi, Verification } from "./api.js";
import { pitiProblemText } from "./errors.js";
import { canRequestAgreement, canSubmit } from "./rules.js";

let {
  api,
  merchant,
  verification,
  tz,
  onsubmitted,
}: {
  api: PitiApi;
  merchant: Merchant;
  verification: Verification | null;
  tz: string;
  onsubmitted: (v: Verification) => void;
} = $props();

const m = messages.piti;
let sending = $state(false);
let asking = $state(false);
let error = $state<string | null>(null);
let agreement = $state<Agreement | null>(null);

const ready = $derived(canSubmit(merchant, verification));
const sentAlready = $derived(
  merchant.verification_status === "submitted" || merchant.verification_status === "approved",
);
const signStatus = $derived(merchant.agreement_status ?? agreement?.status ?? null);

async function submit() {
  if (sending || !ready) return;
  sending = true;
  error = null;
  const r = await api.submit();
  sending = false;
  if (!r.ok) {
    error = pitiProblemText(r.problem);
    return;
  }
  toast.success(m.submit.sent);
  onsubmitted(r.data);
}

async function requestLink() {
  if (asking) return;
  asking = true;
  error = null;
  const r = await api.agreementLink();
  asking = false;
  if (!r.ok) {
    error = pitiProblemText(r.problem);
    return;
  }
  agreement = r.data;
  toast.success(m.agreement.sentToast);
}
</script>

<Panel title={m.submit.title} description={m.submit.lead} testid="piti-submit">
  {#if sentAlready}
    <p class="text-[13px] text-foreground-2" role="status">{m.submit.already}</p>
  {:else}
    {#if verification && verification.missing.length > 0}
      <p class="text-[13px] text-muted-foreground">{fill(m.submit.blocked, { items: verification.missing.join(", ") })}</p>
    {/if}
    <div><Button disabled={!ready || sending} onclick={() => void submit()} data-testid="piti-send">{sending ? m.submit.sending : m.submit.action}</Button></div>
  {/if}

  <div class="grid gap-2 border-t border-border-2 pt-3" data-testid="piti-agreement">
    <h3 class="text-[14px] font-semibold">{m.agreement.title}</h3>
    {#if signStatus === "signed"}
      <p class="text-[13px] text-foreground-2" role="status">{m.agreement.signed}</p>
    {:else if signStatus === "parent_to_sign"}
      <p class="text-[13px] text-foreground-2">{m.agreement.waiting}</p>
    {:else if canRequestAgreement(merchant)}
      <p class="text-[13px] text-foreground-2">{m.agreement.lead}</p>
      <div><Button variant="outline" disabled={asking} onclick={() => void requestLink()} data-testid="piti-sign-link">{asking ? m.agreement.requesting : m.agreement.request}</Button></div>
      {#if agreement?.link_sent_at}
        <p class="text-xs text-muted-foreground" role="status">
          {fill(m.agreement.sentAt, { when: dateTimeIn(agreement.link_sent_at, tz) })}
          {#if agreement.link_expires_at}{fill(m.agreement.expires, { when: dateTimeIn(agreement.link_expires_at, tz) })}{/if}
        </p>
      {/if}
    {:else}
      <p class="text-[13px] text-muted-foreground">{m.agreement.notYet}</p>
    {/if}
  </div>
  {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
</Panel>
