<script lang="ts">
// The one switch of receipt reviews (PAR-10, off by default). It saves at once (its own endpoint, not the settings
// form), so it sits on its own in the Struk tab and on the Ulasan page. Read-only without settings.manage.
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import SwitchRow from "#lib/ui/switch-row.svelte";
import { ReviewsApi, reviewsProblemText } from "./api.js";

let { onchange }: { onchange?: (enabled: boolean) => void } = $props();
const m = messages.reviews.setting;
const api = new ReviewsApi(makeApiClient(), () => session.businessId);

let enabled = $state(false);
let known = $state(false);
let saved = false; // the value the server holds
const canSwitch = $derived(session.can("settings.manage"));

$effect(() => {
  void session.businessId;
  if (!session.can("report.view")) return;
  void api.list({ limit: 1 }).then((r) => {
    if (!r.ok) return;
    saved = r.data.enabled;
    enabled = r.data.enabled;
    known = true;
  });
});

$effect(() => {
  const want = enabled;
  if (!known || want === saved) return;
  void api.setEnabled(want).then((r) => {
    if (!r.ok) {
      toast.error(reviewsProblemText(r.problem));
      enabled = saved;
      return;
    }
    saved = r.data.enabled;
    toast.success(m.saved);
    onchange?.(saved);
  });
});
</script>

<SwitchRow label={m.label} hint={canSwitch ? m.hint : `${m.hint} ${m.onlyOwner}`} bind:checked={enabled} disabled={!canSwitch || !known} testid="reviews-switch" />
