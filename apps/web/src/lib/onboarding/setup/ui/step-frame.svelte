<script lang="ts">
// The frame of one step (spec "Alur", "Aksesibilitas"): written "Langkah n dari m", one <h1> that takes focus when the
// step changes, a lead, the step's body, and the buttons. Enter in a field is "Lanjut" (the body sits in the form).
import { Button } from "@pos/ui/ui/button";
import type { Snippet } from "svelte";
import { tick } from "svelte";
import { messages } from "#lib";
import { fill } from "../../../catalog/text.js";
import SetupArt from "../art.svelte";
import type { SetupWizard } from "../state.svelte.js";

let { wizard, art, children }: { wizard: SetupWizard; art?: string; children: Snippet } = $props();

const m = messages.setupUi;
const names = messages.setup.steps;

const step = $derived(wizard.step);
const n = $derived(wizard.stepIndex + 1);
const total = $derived(wizard.steps.length);
const progress = $derived(fill(m.progress, { n, total }));
const canSuggest = $derived(wizard.stepIndex >= 1 && !wizard.isLast && wizard.answers.subtype !== null);

let heading = $state<HTMLHeadingElement>();
let first = true;

// Focus goes to the heading after a step change (not on the very first paint: the page title is read then).
$effect(() => {
  void step;
  if (first) {
    first = false;
    return;
  }
  void tick().then(() => heading?.focus());
});

function submit(event: SubmitEvent) {
  event.preventDefault();
  if (!wizard.isLast) wizard.next();
}
</script>

<form class="grid gap-5" onsubmit={submit} novalidate data-testid="setup-step" data-step={step}>
  <header class="grid gap-2">
    <p class="text-[13px] text-muted-foreground" aria-hidden="true" data-testid="setup-progress">{progress} · {names[step]}</p>
    <div class="flex items-start gap-3">
      {#if art}<SetupArt key={art} size={56} eager class="hidden sm:block" />{/if}
      <div class="grid min-w-0 gap-1">
        <h1 bind:this={heading} tabindex="-1" class="text-[22px] font-medium tracking-[-0.5px] outline-none sm:text-[26px] sm:tracking-[-0.6px]">
          <span class="sr-only">{fill(m.progressAria, { n, total, name: names[step] })}. </span>{m.stepTitles[step]}
        </h1>
        <p class="max-w-2xl text-[14px] text-foreground-2">{m.stepLeads[step]}</p>
      </div>
    </div>
  </header>

  {@render children()}

  {#if !wizard.isLast}
    <div class="sticky bottom-0 z-10 -mx-4 flex flex-wrap items-center gap-2 border-t border-border bg-background px-4 py-3 sm:static sm:mx-0 sm:border-0 sm:bg-transparent sm:px-0 sm:py-0" data-testid="setup-nav">
      {#if wizard.stepIndex > 0}
        <Button type="button" variant="outline" class="min-h-11" onclick={() => wizard.back()}>{m.back}</Button>
      {/if}
      <Button type="button" variant="ghost" class="min-h-11" onclick={() => wizard.skipStep()}>{m.skipStep}</Button>
      {#if canSuggest}
        <Button type="button" variant="ghost" class="min-h-11 text-primary-strong" onclick={() => wizard.useSuggestions()}>{m.useSuggestions}</Button>
      {/if}
      <Button type="submit" class="ms-auto min-h-11 min-w-28">{m.next}</Button>
    </div>
  {/if}
</form>
