<script lang="ts">
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { fill, messages } from "#lib";

const m = messages.kasir.print;

interface Props {
  /** Receipts that are not on paper and not on their way. */
  count: number;
  onretry: () => void;
}

let { count, onretry }: Props = $props();
</script>

{#if count > 0}
  <div class="px-4 pt-3" data-testid="print-banner">
    <Alert variant="warning" class="flex items-center justify-between gap-3">
      <AlertDescription>{fill(m.banner, { count: String(count) })}</AlertDescription>
      <Button variant="outline" class="h-[44px] shrink-0" data-testid="print-banner-retry" onclick={onretry}>{m.bannerRetry}</Button>
    </Alert>
  </div>
{/if}
