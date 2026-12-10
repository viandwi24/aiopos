<script lang="ts">
import type { LayoutProps } from "./$types";

let { children }: LayoutProps = $props();
</script>

<!-- Public pages: receipts, sign-up. Centered column, no navigation. -->
<div class="mx-auto min-h-dvh max-w-2xl p-6">
  {@render children()}
</div>
