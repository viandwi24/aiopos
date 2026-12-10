<script lang="ts">
// Step 6: at most six module cards on the main path, the rest folded into "Modul lain yang mungkin berguna".
// Cards come from the server's module list through the engine, so a new module shows up without changing this file.
import { messages } from "#lib";
import { billingStore } from "../../../billing/instance.js";
import { fill } from "../../../catalog/text.js";
import { moduleInfo } from "../../../platform/summary.js";
import { pickCards, type SetupCard, setModuleAnswer } from "../cards.js";
import type { SetupWizard } from "../state.svelte.js";
import type { InlineValue } from "../types-plan.js";
import ModuleCard from "./module-card.svelte";

let { wizard }: { wizard: SetupWizard } = $props();
const m = messages.setupUi.modules;
const uid = $props.id();

const modules = $derived(wizard.current?.modules ?? []);
const picked = $derived(pickCards(wizard.answers, modules));
const kind = $derived(
  wizard.answers.subtype ? messages.setup.subtypes[wizard.answers.subtype].toLowerCase() : null,
);
let openMore = $state(false);

function nameOf(key: string): string {
  return moduleInfo(key, modules.find((x) => x.key === key)?.name).name;
}

/** Prerequisites that are off and not answered "Ya": they come along (spec: "Meja ikut dinyalakan"). */
function alsoOn(card: SetupCard): string[] {
  return card.dependsOn
    .filter(
      (d) => modules.some((x) => x.key === d && !x.active) && wizard.answers.modules[d]?.answer !== "yes",
    )
    .map(nameOf);
}

function trial(card: SetupCard): string | null {
  const o = billingStore.overview;
  const b = o?.modules.find((x) => x.key === card.key);
  return o?.enforced && b?.action === "trial" ? fill(m.trial, { days: b.trial_days }) : null;
}

function answer(card: SetupCard, value: "yes" | "later") {
  wizard.change((a) => setModuleAnswer(a, card.key, value, modules));
  void wizard.setupApi.event("setup_module_answered", {
    module_key: card.key,
    answer: value,
    preselected: card.preselected,
    source: card.lane,
  });
}

function input(card: SetupCard, id: string, value: InlineValue) {
  wizard.change((a) => {
    const now = a.modules[card.key] ?? { answer: "yes" as const, inputs: {} };
    return {
      ...a,
      modules: { ...a.modules, [card.key]: { ...now, inputs: { ...now.inputs, [id]: value } } },
    };
  });
}
</script>

{#snippet cardOf(card: SetupCard)}
  <li>
    <ModuleCard {card} answer={wizard.answers.modules[card.key]} alsoOn={alsoOn(card)} note={trial(card)} {kind} onanswer={(v) => answer(card, v)} oninput={(id, v) => input(card, id, v)} />
  </li>
{/snippet}

<div class="grid gap-4">
  {#if picked.main.length === 0}
    <p class="rounded-xl border border-dashed border-input px-4 py-5 text-[14px] text-foreground-2">{m.none}</p>
  {:else}
    <ul class="grid gap-3" data-testid="module-cards">
      {#each picked.main as card (card.key)}{@render cardOf(card)}{/each}
    </ul>
  {/if}

  {#if picked.more.length > 0}
    <section class="grid gap-3">
      <h2 class="text-[15px] font-semibold">{m.more}</h2>
      <button type="button" class="min-h-11 w-fit text-[14px] font-medium text-primary-strong hover:text-primary-hover" aria-expanded={openMore} aria-controls={`${uid}-more`} onclick={() => (openMore = !openMore)}>
        {openMore ? m.moreHide : fill(m.moreShow, { n: picked.more.length })}
      </button>
      {#if openMore}
        <ul id={`${uid}-more`} class="grid gap-3" data-testid="module-more">
          {#each picked.more as card (card.key)}{@render cardOf(card)}{/each}
        </ul>
      {/if}
    </section>
  {/if}
</div>
