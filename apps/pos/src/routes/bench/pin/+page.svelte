<script lang="ts">
// Replaced at build time: without VITE_POS_BENCH=1 this import is cut out and the page is never built.
const page = import.meta.env.VITE_POS_BENCH === "1" ? import("#lib/bench/bench-page.svelte") : null;
</script>

{#if page}
  {#await page then loaded}
    <loaded.default />
  {/await}
{/if}
