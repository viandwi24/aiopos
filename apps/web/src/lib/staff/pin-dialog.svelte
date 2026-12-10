<script lang="ts">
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
import { toast } from "@pos/ui/ui/sonner";
import { untrack } from "svelte";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import type { Person } from "./api.js";
import { staffProblemText } from "./errors.js";
import { pinHint, pinPairError } from "./rules.js";
import type { StaffStore } from "./staff.svelte.js";

type Props = {
  open: boolean;
  /** Whose PIN. A disabled person comes back active with the new PIN. */
  person: Person | null;
  store: StaffStore;
  onsaved: () => void;
};

let { open = $bindable(), person, store, onsaved }: Props = $props();

const m = messages.staff.pinDialog;

let pin = $state("");
let again = $state("");
let errors = $state<{ pin?: string; again?: string }>({});
let formError = $state<string | null>(null);
let saving = $state(false);

const activating = $derived(person?.status === "disabled");

$effect(() => {
  if (open)
    untrack(() => {
      pin = "";
      again = "";
      errors = {};
      formError = null;
      saving = false;
    });
});

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (!person || saving) return;
  formError = null;
  errors = pinPairError(person.role, pin, again);
  if (errors.pin || errors.again) return;
  saving = true;
  const result = await store.update(person.id, activating ? { status: "active", pin } : { pin });
  saving = false;
  if (!result.ok) {
    formError = staffProblemText(result.problem);
    return;
  }
  open = false;
  toast.success(activating ? m.activated : m.done);
  onsaved();
}
</script>

<Dialog bind:open>
  <DialogContent>
    <form class="grid gap-4" onsubmit={submit} novalidate>
      <DialogHeader>
        <DialogTitle>{fill(activating ? m.activateTitle : m.title, { name: person?.display_name ?? "" })}</DialogTitle>
        <DialogDescription>{activating ? m.activateLead : m.lead}</DialogDescription>
      </DialogHeader>
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}
      <Field
        label={messages.staff.form.pinNew}
        type="password"
        inputmode="numeric"
        autocomplete="new-password"
        maxlength={6}
        hint={person ? pinHint(person.role) : undefined}
        bind:value={pin}
        error={errors.pin}
      />
      <Field
        label={messages.staff.form.pinConfirm}
        type="password"
        inputmode="numeric"
        autocomplete="new-password"
        maxlength={6}
        bind:value={again}
        error={errors.again}
      />
      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => (open = false)}>{m.cancel}</Button>
        <Button type="submit" disabled={saving}>{activating ? m.activate : m.save}</Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>
