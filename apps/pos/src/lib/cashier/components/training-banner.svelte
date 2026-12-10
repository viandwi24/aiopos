<script lang="ts">
// Always-visible strip of training mode (docs/specs/training-mode.md). Solid `warning` (DESIGN.md: text on it is
// `foreground`), so it cannot be mistaken for the soft banners of the real cashier.
import { Button } from "@pos/ui/ui/button";
import FlaskIcon from "phosphor-svelte/lib/Flask";
import { messages } from "#lib";

const m = messages.kasir.training;

interface Props {
  ending: boolean;
  onexit: () => void;
}

let { ending, onexit }: Props = $props();
</script>

<div class="flex shrink-0 items-center justify-between gap-3 bg-warning px-4 py-2 text-foreground" role="status" data-testid="training-banner">
  <p class="flex min-w-0 items-center gap-2 text-[15px] font-semibold">
    <FlaskIcon aria-hidden="true" class="size-5 shrink-0" weight="fill" />
    <span class="truncate">{m.banner}</span>
    <span class="hidden text-[13px] font-normal lg:inline">{m.bannerLead}</span>
  </p>
  <Button variant="outline" class="h-[44px] shrink-0 bg-background" disabled={ending} onclick={onexit} data-testid="training-exit">
    {ending ? m.exiting : m.exit}
  </Button>
</div>
