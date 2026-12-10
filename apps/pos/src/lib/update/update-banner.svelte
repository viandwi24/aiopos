<script lang="ts">
import { Button } from "@pos/ui/ui/button";
import { messages } from "#lib";
import { update } from "./update.svelte.js";

const m = messages.update;
</script>

{#if update.ready}
  <div
    role="status"
    data-testid="update-banner"
    class="fixed inset-x-3 bottom-3 z-50 mx-auto flex max-w-xl flex-wrap items-center justify-between gap-3 rounded-lg border border-input bg-popover p-3 text-popover-foreground shadow-lg"
  >
    <p>{m.ready}</p>
    <div class="flex gap-2">
      <Button size="lg" variant="ghost" onclick={() => update.dismiss()}>{m.later}</Button>
      <Button size="lg" onclick={() => update.apply()}>{m.reload}</Button>
    </div>
  </div>
{/if}
