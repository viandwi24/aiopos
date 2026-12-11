<script lang="ts">
// Step 4: payment methods on or off (cash always on, QRIS only pointed to) and the tax question. The tax default is
// "Tidak"; with "Ya" the owner types every number (spec invariant 3: nothing is pre-filled with a rate of ours).

import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { messages } from "#lib";
import SwitchRow from "../../../ui/switch-row.svelte";
import type { SetupWizard } from "../state.svelte.js";
import TaxFields from "./tax-fields.svelte";

let { wizard }: { wizard: SetupWizard } = $props();
const m = messages.setupUi.payments;
const methods = $derived((wizard.current?.paymentMethods ?? []).filter((p) => p.kind !== "qris"));
const wanted = $derived(wizard.answers.payments ?? {});
const taxError = $derived(
  wizard.error === "taxNumber" ? m.taxNumber : wizard.error === "taxFormat" ? m.taxFormat : null,
);

function setMethod(code: string, on: boolean) {
  wizard.change((a) => ({ ...a, payments: { ...(a.payments ?? {}), [code]: on } }));
}
</script>

<div class="grid gap-5">
  <section class="grid gap-1 rounded-xl border border-border bg-card px-4 py-2" aria-label={m.methods}>
    <h2 class="pt-2 text-[15px] font-semibold">{m.methods}</h2>
    <div class="divide-y divide-border-2">
      {#each methods as p (p.code)}
        {#if p.kind === "cash"}
          <div class="flex items-center justify-between gap-3 py-3">
            <p class="text-[14px] font-medium">{p.name}</p>
            <Badge variant="secondary">{m.cashAlways}</Badge>
          </div>
        {:else}
          <SwitchRow label={p.name} bind:checked={() => wanted[p.code] ?? p.active, (on) => setMethod(p.code, on)} />
        {/if}
      {/each}
    </div>
    <p class="py-2 text-[13px] text-muted-foreground">{m.qris} <a href="/admin/pembayaran/digital" data-testid="setup-qris-link" class="font-medium text-primary-strong hover:text-primary-hover">{m.qrisOpen}</a></p>
  </section>

  <TaxFields {wizard} />
  {#if taxError}<Alert variant="destructive" role="alert"><AlertDescription>{taxError}</AlertDescription></Alert>{/if}
</div>
