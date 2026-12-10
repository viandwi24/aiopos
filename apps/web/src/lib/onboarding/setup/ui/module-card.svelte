<script lang="ts">
// One module card (spec step 6): picture, question, a paragraph, two radios "Ya, nyalakan" / "Nanti saja", and the
// small field when the answer is yes. A module that is on already says "Sudah aktif" with a "Buka" link and has no
// radio at all (this wizard never switches anything off).
import { cn } from "@pos/ui";
import { Badge } from "@pos/ui/ui/badge";
import { messages } from "#lib";
import { fill } from "../../../catalog/text.js";
import { moduleHref } from "../../../platform/module-icons.js";
import SetupArt from "../art.svelte";
import type { SetupCard } from "../cards.js";
import { setupText } from "../text.js";
import type { InlineValue, ModuleAnswer } from "../types-plan.js";
import ModuleInputs from "./module-inputs.svelte";

let {
  card,
  answer,
  alsoOn = [],
  note,
  kind,
  onanswer,
  oninput,
}: {
  card: SetupCard;
  answer?: ModuleAnswer;
  /** Names of prerequisite modules that come along when this one is "Ya". */
  alsoOn?: string[];
  note?: string | null;
  /** Label of the shop kind when the card is suggested for it. */
  kind?: string | null;
  onanswer: (a: "yes" | "later") => void;
  oninput: (id: string, value: InlineValue) => void;
} = $props();

const m = messages.setupUi.modules;
const uid = $props.id();
const yes = $derived(answer?.answer === "yes");
const href = $derived(moduleHref(card.key));
const question = $derived(card.generic ? card.name : setupText(card.setup.questionKey));
const about = $derived(
  card.generic
    ? (card.description ?? setupText(card.setup.descriptionKey))
    : setupText(card.setup.descriptionKey),
);
const visibleInputs = $derived((card.setup.inline ?? []).length > 0);
</script>

<article class={cn("grid gap-3 rounded-xl border bg-card p-4", yes ? "border-primary" : "border-border")} data-testid="module-card" data-module={card.key} aria-labelledby={`${uid}-q`}>
  <div class="flex items-start gap-3">
    <SetupArt key={card.setup.illustration} size={72} />
    <div class="grid min-w-0 gap-1">
      <div class="flex flex-wrap items-center gap-1.5">
        {#if card.active}<Badge variant="success">{m.active}</Badge>{/if}
        {#if card.mock}<Badge variant="secondary">{m.mock}</Badge>{/if}
        {#if kind && card.fit !== "hide" && !card.active}<Badge variant="brand">{fill(m.suggested, { kind })}</Badge>{/if}
      </div>
      <h3 id={`${uid}-q`} class="text-[15px] font-semibold">{question}</h3>
      <p class="text-[14px] text-foreground-2">{about}</p>
      {#if note}<p class="text-[13px] text-muted-foreground">{note}</p>{/if}
    </div>
  </div>

  {#if card.active}
    {#if href}<a class="min-h-11 w-fit py-2.5 text-[14px] font-medium text-primary-strong hover:text-primary-hover" {href}>{m.open}</a>{/if}
  {:else}
    <fieldset class="flex flex-wrap gap-2">
      <legend class="sr-only">{question}</legend>
      {#each [["yes", m.yes], ["later", m.later]] as const as [value, label] (value)}
        {@const on = value === "yes" ? yes : !yes}
        <label class={cn("relative inline-flex min-h-11 cursor-pointer items-center gap-2 rounded-lg border px-4 text-[14px] has-[:focus-visible]:shadow-ring", on ? "border-primary bg-brand-soft font-medium" : "border-input")}>
          <input type="radio" class="size-4 accent-[var(--primary)]" name={`${uid}-answer`} checked={on} onchange={() => onanswer(value)} />
          {label}
        </label>
      {/each}
    </fieldset>
    {#if yes && alsoOn.length > 0}
      <p class="text-[13px] text-foreground-2" role="status">{alsoOn.map((n) => fill(m.alsoOn, { name: n })).join(". ")}</p>
    {/if}
    {#if yes && visibleInputs}
      <div class="grid gap-2">
        <ModuleInputs setup={card.setup} values={answer?.inputs ?? {}} onset={oninput} />
      </div>
    {/if}
  {/if}
</article>
