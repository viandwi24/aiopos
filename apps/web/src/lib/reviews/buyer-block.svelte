<script lang="ts">
// "Nilai toko ini" on the digital receipt (PAR-10). Shown only when the business switched reviews on (the receipt
// carries `review`). Anonymous: stars, an optional remark and an optional nickname; nothing else is asked or sent.
import { createApiClient } from "@pos/contracts";
import { Button } from "@pos/ui/ui/button";
import { Textarea } from "@pos/ui/ui/textarea";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import StarIcon from "phosphor-svelte/lib/Star";
import { messages } from "#lib";
import { fill } from "#lib/catalog/text.js";
import { PUBLIC_API_URL } from "$app/env/public";
import { MAX_COMMENT, MAX_NICKNAME, submitReview } from "./api.js";

let { token, submitted = false }: { token: string; submitted?: boolean } = $props();
const m = messages.reviews.buyer;

let rating = $state(0);
let comment = $state("");
let nickname = $state("");
let busy = $state(false);
let error = $state<string | null>(null);
let done = $state(false);
let doneBefore = $state(false);

const finished = $derived(done || submitted || doneBefore);

async function send(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  if (rating < 1) {
    error = m.pickStars;
    return;
  }
  busy = true;
  error = null;
  // Same client as the receipt page: no cookie, no Referer, so the token goes nowhere but the API.
  const client = createApiClient(`${PUBLIC_API_URL}/v1`, {
    fetch,
    credentials: "omit",
    referrerPolicy: "no-referrer",
  });
  const result = await submitReview(client, token, { rating, comment, nickname });
  busy = false;
  if (result.ok) done = true;
  else if (result.already) doneBefore = true;
  else error = result.message;
}
</script>

<section class="grid w-full max-w-sm gap-3 rounded-xl border border-border bg-card p-4" aria-labelledby="review-title" data-testid="review-block">
  {#if finished}
    <div class="grid justify-items-center gap-2 py-2 text-center" role="status" data-testid="review-thanks">
      <CheckCircleIcon class="size-8 text-success-text" weight="fill" aria-hidden="true" />
      <p id="review-title" class="text-[15px] font-semibold">{done ? m.thanksTitle : m.already}</p>
      {#if done}<p class="text-[13px] text-foreground-2">{m.thanks}</p>{/if}
    </div>
  {:else}
    <form class="grid gap-3" onsubmit={send} novalidate>
      <div class="grid gap-1">
        <h2 id="review-title" class="text-[15px] font-semibold">{m.title}</h2>
        <p class="text-[13px] text-foreground-2">{m.lead}</p>
      </div>
      <div class="grid gap-1.5">
        <div class="flex justify-between gap-1" role="radiogroup" aria-label={m.starsLabel}>
          {#each [1, 2, 3, 4, 5] as n (n)}
            <button
              type="button"
              role="radio"
              aria-checked={rating === n}
              aria-label={fill(messages.reviews.buyer.star, { n })}
              class="grid size-11 flex-1 place-items-center rounded-lg text-warning-text outline-none hover:bg-secondary focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
              onclick={() => {
                rating = n;
                error = null;
              }}
              data-testid={`review-star-${n}`}
            >
              <StarIcon class="size-7" weight={n <= rating ? "fill" : "regular"} aria-hidden="true" />
            </button>
          {/each}
        </div>
        <p class="min-h-5 text-center text-[13px] text-foreground-2" aria-live="polite">{rating > 0 ? m.stars[rating - 1] : ""}</p>
      </div>
      <div class="grid gap-1.5">
        <label for="review-comment" class="text-[13px] font-medium">{m.comment}</label>
        <Textarea id="review-comment" rows={3} maxlength={MAX_COMMENT} bind:value={comment} data-testid="review-comment" />
        <p class="num text-right text-xs text-muted-foreground">{fill(m.commentCount, { n: [...comment].length, max: MAX_COMMENT })}</p>
      </div>
      <div class="grid gap-1.5">
        <label for="review-nickname" class="text-[13px] font-medium">{m.nickname}</label>
        <input
          id="review-nickname"
          class="h-9 rounded-md border border-input bg-background px-3 text-[14px] outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          maxlength={MAX_NICKNAME}
          autocomplete="off"
          bind:value={nickname}
          data-testid="review-nickname"
        />
        <p class="text-xs text-muted-foreground">{m.privacy}</p>
      </div>
      {#if error}<p class="text-[13px] text-destructive-text" role="alert" data-testid="review-error">{error}</p>{/if}
      <Button type="submit" disabled={busy} data-testid="review-submit">{busy ? m.sending : m.submit}</Button>
    </form>
  {/if}
</section>
