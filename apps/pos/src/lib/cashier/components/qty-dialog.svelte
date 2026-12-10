<script lang="ts">
import { Field } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { fill, messages } from "#lib";
import { formatQty, parseQty } from "../cart";

const m = messages.kasir.qty;

interface Props {
  open: boolean;
  name: string;
  qtyMilli: number;
  onsave: (qtyMilli: number) => void;
}

let { open = $bindable(), name, qtyMilli, onsave }: Props = $props();

let value = $state("");
let invalid = $state(false);

// Start from the current quantity each time the dialog opens.
$effect(() => {
  if (open) {
    value = formatQty(qtyMilli);
    invalid = false;
  }
});

function submit(e: SubmitEvent) {
  e.preventDefault();
  const parsed = parseQty(value);
  if (parsed === null) {
    invalid = true;
    return;
  }
  onsave(parsed);
  open = false;
}
</script>

<Dialog.Root bind:open>
  <Dialog.Content>
    <form class="grid gap-4" onsubmit={submit}>
      <Dialog.Header>
        <Dialog.Title>{fill(m.title, { name })}</Dialog.Title>
        <Dialog.Description>{m.description}</Dialog.Description>
      </Dialog.Header>
      <!-- TODO(kontrak): no "sold by weight" flag on products yet, so decimals are allowed for every product. -->
      <Field label={m.label} bind:value touch inputmode="decimal" error={invalid ? m.invalid : undefined} class="num" />
      <Dialog.Footer>
        <Button type="button" variant="outline" class="h-[48px]" onclick={() => (open = false)}>{m.cancel}</Button>
        <Button type="submit" class="h-[48px]">{m.save}</Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>
