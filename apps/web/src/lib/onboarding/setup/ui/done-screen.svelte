<script lang="ts">
// The last screen: next steps that match what was installed. No plan offers (spec invariant 4).
import { Button } from "@pos/ui/ui/button";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import { tick } from "svelte";
import { messages } from "#lib";
import { MODULE_SETUPS } from "../modules/index.js";
import type { SetupWizard } from "../state.svelte.js";
import { setupText } from "../text.js";

let { wizard }: { wizard: SetupWizard } = $props();
const m = messages.setupUi.done;
let heading = $state<HTMLHeadingElement>();
$effect(() => {
  void tick().then(() => heading?.focus());
});

/** Modules switched on by this run (or already on before), in plan order. */
const enabled = $derived(
  (wizard.applied?.items ?? []).flatMap((i) => {
    if (i.kind !== "module_enable") return [];
    const r = wizard.results[i.id];
    return r && r.status !== "failed" ? [i.moduleKey] : [];
  }),
);
const links = $derived([
  { href: "/admin/produk", label: m.addProduct },
  { href: "/admin/produk/impor", label: m.importProducts },
  { href: "/admin/perangkat", label: m.pairTablet },
  ...enabled.flatMap((k) =>
    (MODULE_SETUPS[k]?.nextSteps ?? []).map((s) => ({ href: s.href, label: setupText(s.labelKey) })),
  ),
]);
</script>

<section class="grid gap-5" data-testid="setup-done">
  <header class="flex items-start gap-3">
    <CheckCircleIcon class="mt-1 size-7 shrink-0 text-success-text" weight="fill" aria-hidden="true" />
    <div class="grid gap-1">
      <h1 bind:this={heading} tabindex="-1" class="text-[22px] font-medium tracking-[-0.5px] outline-none sm:text-[26px]">{m.title}</h1>
      <p class="text-[14px] text-foreground-2">{wizard.partial ? m.partialLead : m.lead}</p>
    </div>
  </header>
  <section class="grid gap-1 rounded-xl border border-border bg-card p-4" aria-label={m.next}>
    <h2 class="text-[15px] font-semibold">{m.next}</h2>
    <ul class="grid divide-y divide-border-2">
      {#each links as link (link.href)}
        <li><a class="flex min-h-11 items-center py-2 text-[14px] font-medium text-primary-strong hover:text-primary-hover" href={link.href}>{link.label}</a></li>
      {/each}
    </ul>
  </section>
  <div><Button href="/admin" class="min-h-11">{m.home}</Button></div>
</section>
