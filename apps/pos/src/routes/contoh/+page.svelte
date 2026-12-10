<script lang="ts">
import Gallery from "@pos/ui/gallery";
import { Slot } from "@pos/ui/modules";
import { Button } from "@pos/ui/ui/button";
import ArrowLeftIcon from "phosphor-svelte/lib/ArrowLeft";
import { messages } from "#lib";
import { registry } from "#lib/modules/index.js";

const m = messages.example;
const moduleId = "example.note";
let on = $state(false);

function toggle(): void {
  on = !on;
  registry.setActive(on ? [moduleId] : []);
}
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="mx-auto grid max-w-3xl gap-4 p-6">
  <div class="flex items-center gap-3">
    <Button variant="outline" size="icon" href="/" aria-label={m.back}>
      <ArrowLeftIcon aria-hidden="true" />
    </Button>
    <h1 class="text-[26px] font-medium tracking-[-0.6px]">{m.title}</h1>
  </div>
  <Gallery />
  <section class="grid gap-3" data-testid="slot-demo">
    <h2 class="text-lg font-medium">{m.slots.title}</h2>
    <p class="text-foreground-2">{m.slots.lead}</p>
    <div class="flex items-center gap-3">
      <Button variant="outline" onclick={toggle}>{on ? m.slots.disable : m.slots.enable}</Button>
      <Slot name="cashier.order_header" />
    </div>
  </section>
</main>
