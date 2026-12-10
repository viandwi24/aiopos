<script lang="ts">
import { Button } from "@pos/ui/ui/button";
import { messages, text } from "#lib";

const m = messages.public;
</script>

<svelte:head>
  <title>{text(m.title)}</title>
</svelte:head>

<main class="grid gap-5">
  <h1 class="font-wordmark text-[26px] font-medium tracking-[-0.6px]">{text(m.title)}</h1>
  <p class="max-w-xl text-foreground-2">{m.lead}</p>
  <div class="flex flex-wrap gap-2">
    <Button href="/daftar">{m.register}</Button>
    <Button variant="outline" href="/masuk">{m.login}</Button>
    <Button variant="ghost" href="/contoh">{m.toExample}</Button>
  </div>
</main>
