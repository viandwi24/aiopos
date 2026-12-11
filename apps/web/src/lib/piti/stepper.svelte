<script lang="ts">
// The activation steps as a numbered list. Status is text, not only colour (UX principle 9).
import { messages } from "#lib";
import Panel from "../ui/panel.svelte";
import type { StepView } from "./rules.js";

let { steps }: { steps: StepView[] } = $props();
const m = messages.piti.stepper;
</script>

<Panel title={m.title} testid="piti-stepper">
  <ol class="grid gap-1.5 sm:grid-cols-2">
    {#each steps as s, i (s.key)}
      <li class="flex items-center gap-2.5 text-[13px]" data-step={s.key} data-status={s.status} aria-current={s.status === "current" ? "step" : undefined}>
        <span class="num grid size-6 shrink-0 place-items-center rounded-full border text-xs {s.status === 'done' ? 'border-transparent bg-success-soft text-success-text' : s.status === 'current' ? 'border-primary bg-primary text-primary-foreground' : 'border-border text-muted-foreground'}">{i + 1}</span>
        <span class={s.status === "todo" ? "text-muted-foreground" : "font-medium"}>{m.steps[s.key]}</span>
        <span class="text-xs text-muted-foreground">{m[s.status]}</span>
      </li>
    {/each}
  </ol>
</Panel>
