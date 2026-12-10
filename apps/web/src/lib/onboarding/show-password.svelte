<script lang="ts">
// "Tampilkan password": replaces the second "Ulangi password" box (docs/qa/review-ux-flow.md P2-1). The person
// sees what they typed instead of typing it twice.
import { messages } from "#lib";

let { shown = $bindable(false) }: { shown?: boolean } = $props();
const m = messages.onboarding.register;
</script>

<button
  type="button"
  class="w-fit text-[13px] font-medium text-primary-strong hover:text-primary-hover"
  aria-pressed={shown}
  onclick={() => (shown = !shown)}
>
  {shown ? m.hidePassword : m.showPassword}
</button>
