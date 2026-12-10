<script lang="ts">
// Supervisor approval (CORE-07): "PIN supervisor" instead of a refusal. Reusable for any action that needs a
// permission the signed-in person lacks: the caller says why (`text`), passes the people who may approve, and
// gets one grant back (good for one action, 60 s; the engine checks both). The PIN is checked on this device
// against the local hash, with the same wrong-PIN lock as signing in, and never leaves it.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import ShieldCheckIcon from "phosphor-svelte/lib/ShieldCheck";
import { messages } from "#lib";
import type { ApprovalGrant } from "../approval";
import type { ApproveResult } from "../engine";
import type { StaffChoice } from "../staff";
import PinScreen from "./pin-screen.svelte";

const m = messages.kasir.approval;

interface Props {
  open: boolean;
  /** Why the approval is asked, with the amount or percentage in it. */
  text: string;
  /** People who may approve this action on this device (never the person asking). */
  choices: StaffChoice[];
  onapprove: (staffId: string, pin: string) => Promise<ApproveResult>;
  ongrant: (grant: ApprovalGrant) => void;
  oncancel: () => void;
}

let { open, text, choices, onapprove, ongrant, oncancel }: Props = $props();

async function check(staffId: string, pin: string) {
  const r = await onapprove(staffId, pin);
  if (!r.ok) return r;
  ongrant(r.grant);
  // PinScreen only needs to know it went through; the dialog closes from the caller.
  return {
    ok: true as const,
    session: { membership_id: r.grant.approver_id, display_name: r.grant.approver_name },
  };
}
</script>

<Dialog.Root {open} onOpenChange={(o) => !o && oncancel()}>
  <Dialog.Content showCloseButton={false} class="sm:max-w-[520px]" data-testid="approval-dialog">
    {#if open}
      <Dialog.Header>
        <div class="flex items-center gap-2">
          <ShieldCheckIcon aria-hidden="true" class="size-6 text-brand-text" />
          <Dialog.Title>{m.title}</Dialog.Title>
        </div>
        <Dialog.Description data-testid="approval-text">{text}</Dialog.Description>
      </Dialog.Header>
      {#if choices.length === 0}
        <Alert variant="warning" data-testid="approval-none"><AlertDescription>{m.none}</AlertDescription></Alert>
      {:else}
        <p class="text-[14px] text-foreground-2">{m.lead}</p>
        <PinScreen staff={choices} empty="none" onsignin={check} />
      {/if}
      <Dialog.Footer>
        <Button variant="outline" class="h-[48px]" onclick={oncancel} data-testid="approval-cancel">{m.cancel}</Button>
      </Dialog.Footer>
    {/if}
  </Dialog.Content>
</Dialog.Root>
