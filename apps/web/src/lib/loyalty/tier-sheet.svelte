<script lang="ts">
// Add or edit one tier: a name, the points it starts at, and the multiplier. Three fields.
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@pos/ui/ui/sheet";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import { type LoyaltyApi, loyaltyProblemText, type Tier } from "./api.js";
import { multiplierText, parseScaled, parseWhole } from "./pure.js";

type Props = { open: boolean; tier: Tier | null; api: LoyaltyApi; onsaved: () => void };
let { open = $bindable(), tier, api, onsaved }: Props = $props();
const s = messages.loyalty.tiers;

let name = $state("");
let minPoints = $state("");
let multiplier = $state("");
let errors = $state<Record<string, string>>({});
let formError = $state<string | null>(null);
let busy = $state(false);
let shownFor = $state<string | null>(null);

$effect(() => {
  if (!open) {
    shownFor = null;
    return;
  }
  const key = tier?.id ?? "new";
  if (shownFor === key) return;
  shownFor = key;
  name = tier?.name ?? "";
  minPoints = tier ? String(tier.min_points) : "";
  multiplier = tier ? multiplierText(tier.earn_multiplier_bp) : "1";
  errors = {};
  formError = null;
});

async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (busy) return;
  formError = null;
  const bad: Record<string, string> = {};
  const trimmed = name.trim();
  const mp = parseWhole(minPoints);
  const mult = parseScaled(multiplier, 4);
  if (trimmed === "" || [...trimmed].length > 40) bad.name = s.invalid;
  if (mp === null) bad.minPoints = s.invalid;
  if (mult === null || mult < 10000 || mult > 100000) bad.multiplier = s.invalid;
  errors = bad;
  if (Object.keys(bad).length > 0 || mp === null || mult === null) return;
  busy = true;
  const body = { name: trimmed, min_points: mp, earn_multiplier_bp: mult };
  const result = tier ? await api.updateTier(tier.id, body) : await api.createTier({ id: uuidv7(), ...body });
  busy = false;
  if (!result.ok) {
    formError = loyaltyProblemText(result.problem);
    return;
  }
  toast.success(fill(s.saved, { name: trimmed }));
  open = false;
  onsaved();
}
</script>

<Sheet bind:open>
  <SheetContent side="right" class="overflow-y-auto sm:max-w-md">
    <SheetHeader><SheetTitle>{tier ? s.editTitle : s.addTitle}</SheetTitle></SheetHeader>
    <form class="grid content-start gap-4 px-[22px] pb-[22px]" onsubmit={submit} novalidate data-testid="tier-form">
      {#if formError}
        <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
      {/if}
      <Field label={s.name} error={errors.name} maxlength={40} autocomplete="off" bind:value={name} data-testid="tier-name" />
      <Field label={s.minPoints} error={errors.minPoints} inputmode="numeric" autocomplete="off" class="[&_input]:font-mono" bind:value={minPoints} data-testid="tier-min" />
      <Field label={s.multiplier} hint={s.multiplierHint} error={errors.multiplier} inputmode="decimal" autocomplete="off" class="[&_input]:font-mono" bind:value={multiplier} data-testid="tier-multiplier" />
      <div class="flex justify-end gap-2">
        <Button type="button" variant="outline" onclick={() => (open = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={busy} data-testid="tier-submit">{busy ? messages.common.saving : s.save}</Button>
      </div>
    </form>
  </SheetContent>
</Sheet>
