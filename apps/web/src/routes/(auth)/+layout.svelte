<script lang="ts">
import CheckIcon from "phosphor-svelte/lib/Check";
import { messages, text } from "#lib";
import type { LayoutProps } from "./$types";

let { children }: LayoutProps = $props();
const m = messages.onboarding.aside;
</script>

<!-- Sign-in, sign-up and the first business: a quiet dark panel on a laptop, one column on a phone. -->
<div class="grid min-h-dvh bg-background lg:grid-cols-[minmax(360px,440px)_1fr]">
  <aside class="hidden flex-col justify-between bg-sidebar p-10 text-sidebar-foreground lg:flex">
    <p class="font-wordmark text-[17px] font-semibold text-white">{text("{name}")}</p>
    <div class="grid gap-6">
      <p class="text-[26px] leading-tight font-medium tracking-[-0.6px] text-white">{m.title}</p>
      <ul class="grid gap-3">
        {#each m.points as point (point)}
          <li class="flex items-start gap-3 text-[14px]">
            <span class="mt-0.5 grid size-5 shrink-0 place-items-center rounded-full bg-sidebar-accent text-logo" aria-hidden="true">
              <CheckIcon class="size-3" />
            </span>
            {point}
          </li>
        {/each}
      </ul>
    </div>
    <span></span>
  </aside>

  <div class="grid content-center justify-items-center px-5 py-10">
    <div class="w-full max-w-[400px]">
      {@render children()}
    </div>
  </div>
</div>
