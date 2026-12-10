<script lang="ts">
// Loyalti dan promo (MOD-05): four tabs on one page (Poin, Tingkat, Promo, Member). The first tab already shows the
// defaults, so nothing has to be filled in before the module works.
import { SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { LoyaltyApi, loyaltyProblemText } from "#lib/loyalty/api.js";
import MembersTab from "#lib/loyalty/members-tab.svelte";
import PromosTab from "#lib/loyalty/promos-tab.svelte";
import RewardsTab from "#lib/loyalty/rewards-tab.svelte";
import RulesTab from "#lib/loyalty/rules-tab.svelte";
import SettingsTab from "#lib/loyalty/settings-tab.svelte";
import TiersTab from "#lib/loyalty/tiers-tab.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.loyalty;
const api = new LoyaltyApi(makeApiClient(), () => session.businessId);

type Tab = "settings" | "tiers" | "promos" | "rules" | "rewards" | "members";
let tab = $state<Tab>("settings");
let problem = $state<ApiProblem | null>(null);

const canManage = $derived(session.can("loyalty.manage"));
const canBulk = $derived(session.can("loyalty.points_bulk"));
const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403);
const options = [
  { value: "settings" as const, label: m.tabs.settings },
  { value: "tiers" as const, label: m.tabs.tiers },
  { value: "promos" as const, label: m.tabs.promos },
  { value: "rules" as const, label: m.tabs.rules },
  { value: "rewards" as const, label: m.tabs.rewards },
  { value: "members" as const, label: m.tabs.members },
];

function onproblem(p: unknown) {
  problem = p as ApiProblem;
}
</script>

<svelte:head><title>{m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />
  {#if notActive}
    <Alert data-testid="loyalty-not-active"><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if forbidden}
    <Alert variant="destructive" role="alert"><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{loyaltyProblemText(problem)}</AlertDescription></Alert>
  {:else}
    <div><SegmentedControl size="compact" label={m.tabs.label} {options} value={tab} onchange={(v: Tab) => (tab = v)} testid="loyalty-tabs" /></div>
    {#if tab === "settings"}<SettingsTab {api} {canManage} {onproblem} />
    {:else if tab === "tiers"}<TiersTab {api} {canManage} {onproblem} />
    {:else if tab === "promos"}<PromosTab {api} {canManage} {onproblem} />
    {:else if tab === "rules"}<RulesTab {api} {canManage} {onproblem} />
    {:else if tab === "rewards"}<RewardsTab {api} {canManage} {onproblem} />
    {:else}<MembersTab {api} {canManage} {canBulk} {onproblem} />{/if}
  {/if}
</main>
