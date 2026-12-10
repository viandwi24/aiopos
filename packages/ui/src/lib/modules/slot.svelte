<script lang="ts">
// Renders what active modules put in this slot. Nothing renders (and nothing is downloaded) when no module
// is on. One module that fails to load or to render never breaks the screen around it.
import { getModuleRegistry } from "./context.js";
import type { SlotName } from "./registry.js";

let { name, props = {} }: { name: SlotName; props?: Record<string, unknown> } = $props();

const registry = getModuleRegistry();
const entries = $derived(registry.entries(name));
</script>

{#each entries as entry (entry.moduleId)}
  <svelte:boundary>
    {#await entry.load() then Module}
      <Module {...props} />
    {/await}
    {#snippet failed()}{/snippet}
  </svelte:boundary>
{/each}
