<script lang="ts">
// A row of five stars, `value` of them filled. Display only; the number is also written for screen readers.
import StarIcon from "phosphor-svelte/lib/Star";
import { messages } from "#lib";
import { fill } from "#lib/catalog/text.js";

let { value, size = "size-4" }: { value: number; size?: string } = $props();
</script>

<span class="inline-flex items-center gap-0.5 text-warning-text" role="img" aria-label={fill(messages.reviews.buyer.star, { n: value })}>
  {#each [1, 2, 3, 4, 5] as n (n)}
    <StarIcon class={size} weight={n <= value ? "fill" : "regular"} aria-hidden="true" />
  {/each}
</span>
