<script lang="ts">
// Step 1: the shop kind (16 kinds as radio cards). Kinds of the sign-up preset come first, "Jenis lain" opens the rest.
// A kind with another preset asks one short question before it can continue (spec step 1).
import { cn } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { messages } from "#lib";
import SetupArt from "../art.svelte";
import { presetDiffers } from "../flow.js";
import type { SetupWizard } from "../state.svelte.js";
import { orderedSubtypes } from "../subtypes.js";
import type { BusinessSubtype } from "../types.js";

let { wizard }: { wizard: SetupWizard } = $props();
const m = messages.setupUi.type;
const uid = $props.id();

const current = $derived(wizard.current);
const ordered = $derived(orderedSubtypes(current?.preset));
const firstGroup = $derived(ordered.filter((s) => s.preset === current?.preset));
const rest = $derived(ordered.filter((s) => s.preset !== current?.preset));
const chosen = $derived(wizard.answers.subtype);
let openOther = $state(false);
const showRest = $derived(
  openOther || firstGroup.length === 0 || (chosen !== null && rest.some((s) => s.key === chosen)),
);
const asks = $derived(current !== null && presetDiffers(wizard.answers, current));
const label = (key: BusinessSubtype) => messages.setup.subtypes[key];
const error = $derived(
  wizard.error === "typeRequired"
    ? m.typeRequired
    : wizard.error === "presetUndecided"
      ? m.presetUndecided
      : null,
);
</script>

{#snippet card(key: BusinessSubtype, art: string)}
  {@const checked = chosen === key}
  <label
    class={cn(
      "relative flex min-h-14 cursor-pointer items-center gap-3 rounded-lg border bg-card p-2.5 transition-colors has-[:focus-visible]:shadow-ring",
      checked ? "border-primary bg-brand-soft" : "border-input hover:bg-surface-sunken",
    )}
    data-testid="subtype-option"
  >
    <input type="radio" class="sr-only" name={`${uid}-kind`} value={key} {checked} onchange={() => wizard.chooseType(key)} />
    <SetupArt key={art} size={48} />
    <span class="text-[14px] font-medium">{label(key)}</span>
    {#if checked}<span class="ms-auto rounded-sm bg-primary px-1.5 py-0.5 text-[11px] font-medium text-primary-foreground">✓</span>{/if}
  </label>
{/snippet}

<div class="grid gap-4">
  <fieldset class="grid gap-2" aria-describedby={error ? `${uid}-error` : undefined}>
    <legend class="sr-only">{messages.setupUi.stepTitles.type}</legend>
    {#if wizard.source === "register"}<p class="text-[13px] text-muted-foreground">{m.suggestedFor}</p>{/if}
    <div class="grid gap-2 sm:grid-cols-2">
      {#each firstGroup as s (s.key)}{@render card(s.key, s.art)}{/each}
    </div>
    {#if rest.length > 0}
      <button
        type="button"
        class="min-h-11 w-fit text-[14px] font-medium text-primary-strong hover:text-primary-hover"
        aria-expanded={showRest}
        aria-controls={`${uid}-rest`}
        onclick={() => (openOther = !openOther)}
      >
        {showRest ? m.otherHide : m.other}
      </button>
      {#if showRest}
        <div id={`${uid}-rest`} class="grid gap-2 sm:grid-cols-2">
          {#each rest as s (s.key)}{@render card(s.key, s.art)}{/each}
        </div>
      {/if}
    {/if}
  </fieldset>

  {#if asks}
    <fieldset class="grid gap-2 rounded-lg border border-brand-soft-border bg-brand-soft p-3 text-brand-soft-text" data-testid="preset-question">
      <legend class="px-1 text-[14px] font-medium">{m.presetGroup}</legend>
      <p class="text-[14px]">{m.presetTitle}</p>
      <label class="flex min-h-11 cursor-pointer items-center gap-2 text-[14px]">
        <input type="radio" name={`${uid}-preset`} checked={wizard.extras.presetDecided && wizard.answers.confirmPresetChange} onchange={() => wizard.decidePreset(true)} />
        {m.presetChange}
      </label>
      <label class="flex min-h-11 cursor-pointer items-center gap-2 text-[14px]">
        <input type="radio" name={`${uid}-preset`} checked={wizard.extras.presetDecided && !wizard.answers.confirmPresetChange} onchange={() => wizard.decidePreset(false)} />
        {m.presetKeep}
      </label>
    </fieldset>
  {/if}

  {#if error}<Alert variant="destructive" role="alert" id={`${uid}-error`}><AlertDescription>{error}</AlertDescription></Alert>{/if}
</div>
