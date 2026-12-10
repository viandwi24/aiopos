<script lang="ts">
import Gallery from "@pos/ui/gallery";
import { Button } from "@pos/ui/ui/button";
import ArrowLeftIcon from "phosphor-svelte/lib/ArrowLeft";
import { messages } from "#lib";

const m = messages.example;
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-4">
  <div class="flex items-center gap-3">
    <Button variant="outline" size="icon" href="/" aria-label={m.back}>
      <ArrowLeftIcon aria-hidden="true" />
    </Button>
    <h1 class="text-[26px] font-medium tracking-[-0.6px]">{m.title}</h1>
  </div>
  <Gallery />
</main>
