<script lang="ts">
// Slot cashier.line_actions: "Kirim ulang ke dapur" under a cart line, only for a line the kitchen already has a ticket
// for on this tablet. Nothing shows for a line that was never sent, so the sale screen stays as quiet as without the module.

import { onMount } from "svelte";
import { toast } from "#lib/toast.svelte.js";
import { getModuleHost } from "../../cashier/module-host.svelte";
import type { CartLine } from "../../cashier/types";
import { resendLine } from "./actions.js";
import { kitchenMessages as m } from "./messages.js";
import { TICKETS_TABLE, type TicketRow } from "./rows.js";

let { line }: { line: CartLine } = $props();
let sent = $state(false);

onMount(() => {
  void (async () => {
    const host = getModuleHost();
    if (!host) return;
    const rows = await host.store.list<TicketRow>(TICKETS_TABLE);
    sent = rows.some((t) => Array.isArray(t.lines) && t.lines.some((l) => l.order_line_id === line.id));
  })();
});

async function resend(): Promise<void> {
  const host = getModuleHost();
  if (!host) return;
  try {
    await resendLine(host, line.id);
    toast.success(m.resent);
  } catch (e) {
    toast.error(e instanceof Error ? e.message : String(e));
  }
}
</script>

{#if sent && line.status === "active"}
  <button
    type="button"
    class="h-[48px] justify-self-start rounded-md px-2 text-[14px] font-medium text-accent-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
    onclick={resend}
    data-testid="kitchen-resend"
  >{m.resendLine}</button>
{/if}
