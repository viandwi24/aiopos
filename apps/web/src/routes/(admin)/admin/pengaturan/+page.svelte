<script lang="ts">
// Settings (A-12 outlets, A-13 tax/service/rounding, receipt and shift options; #152, CORE-02/03/13).
// Owner only (`settings.manage`). Only changed fields are sent; saving is sensitive, so 403 `reauth_required`
// opens the password prompt and the same change is sent once more. Tablets get the result on their next sync.
import { Field, formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@pos/ui/ui/tabs";
import { Textarea } from "@pos/ui/ui/textarea";
import PlusIcon from "phosphor-svelte/lib/Plus";
import StorefrontIcon from "phosphor-svelte/lib/Storefront";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { AuthApi } from "#lib/auth/api.js";
import { Reauth } from "#lib/auth/reauth.svelte.js";
import ReauthDialog from "#lib/auth/reauth-dialog.svelte";
import { fill } from "#lib/catalog/text.js";
import { DiscountPresetsApi } from "#lib/discount-presets/api.js";
import PresetsPanel from "#lib/discount-presets/presets-panel.svelte";
import { FilesApi } from "#lib/files/api.js";
import LogoField from "#lib/files/logo-field.svelte";
import type { BusinessType } from "#lib/onboarding/rules.js";
import TypePicker from "#lib/onboarding/type-picker.svelte";
import { PaymentMethodsApi } from "#lib/payment-methods/api.js";
import MdrPanel from "#lib/payment-methods/mdr-panel.svelte";
import MethodsPanel from "#lib/payment-methods/methods-panel.svelte";
import ReceiptSettingsPreview from "#lib/receipts/receipt-settings-preview.svelte";
import ReviewsSwitch from "#lib/reviews/setting-switch.svelte";
import { type Outlet, SettingsApi } from "#lib/settings/api.js";
import ChargesSection from "#lib/settings/charges-section.svelte";
import { settingsProblemText } from "#lib/settings/errors.js";
import {
  type DraftErrors,
  draftOf,
  isDirty,
  MAX_FOOTER,
  ORDER_TYPES,
  patchOf,
  ROUNDING_MODES,
  ROUNDING_UNITS,
  rupiahInput,
  SERVER_FIELDS,
  type Settings,
  type SettingsDraft,
} from "#lib/settings/form.js";
import OutletDialog from "#lib/settings/outlet-dialog.svelte";
import OutletProfile from "#lib/settings/outlet-profile.svelte";
import ReceiptAdvanced from "#lib/settings/receipt-advanced.svelte";
import { businessStore } from "#lib/shell/instance.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import Panel from "#lib/ui/panel.svelte";
import Select from "#lib/ui/select.svelte";
import SwitchRow from "#lib/ui/switch-row.svelte";

const m = messages.settings;
const client = makeApiClient();
const api = new SettingsApi(client, () => session.businessId);
const reauth = new Reauth(new AuthApi(client));
const methodsApi = new PaymentMethodsApi(client, () => session.businessId);
const presetsApi = new DiscountPresetsApi(client, () => session.businessId);
const filesApi = new FilesApi(client, () => session.businessId);
let logoFileId = $state<string | null>(null);

const isOwner = $derived(session.business?.role === "owner");
// A manager with discount.manage opens this page for the Diskon tab only; every other tab (and the settings read, which
// needs settings.manage) stays with the owner.
const discountsOnly = $derived(!isOwner && session.can("discount.manage"));
const business = $derived(businessStore.current);

let tab = $state(session.business?.role === "owner" ? "money" : "discounts");
let saved = $state<Settings | null>(null);
let draft = $state<SettingsDraft | null>(null);
let errors = $state<DraftErrors>({});
let loadError = $state<string | null>(null);
let saveError = $state<string | null>(null);
let saving = $state(false);
const dirty = $derived(saved !== null && draft !== null && isDirty(saved, draft));

let outlets = $state<Outlet[] | null>(null);
let outletsError = $state<string | null>(null);
let outletOpen = $state(false);

let preset = $state<BusinessType | "">("");
let presetSaving = $state(false);
$effect(() => {
  if (business && !presetSaving) preset = business.preset;
});

async function load() {
  loadError = null;
  const [s, o] = await Promise.all([api.get(), api.outlets()]);
  if (s.ok) {
    saved = s.data;
    logoFileId = s.data.logo_file_id ?? null;
    draft = draftOf(s.data);
  } else {
    loadError = settingsProblemText(s.problem);
  }
  if (o.ok) outlets = o.data;
  else outletsError = settingsProblemText(o.problem);
}

onMount(() => {
  if (isOwner) void load();
});

/** Sends the change; on 403 `reauth_required` asks for the password and sends the same change once more. */
async function save() {
  if (!saved || !draft || saving) return;
  saveError = null;
  const result = patchOf(saved, draft);
  if (!result.ok) {
    errors = result.errors;
    return;
  }
  errors = {};
  if (Object.keys(result.patch).length === 0) {
    toast.info(m.noChange);
    return;
  }
  saving = true;
  let answer = await api.update(result.patch);
  if (!answer.ok && answer.problem.code === "reauth_required" && (await reauth.ask())) {
    answer = await api.update(result.patch);
  }
  saving = false;
  if (!answer.ok) {
    const fields: DraftErrors = {};
    for (const f of answer.problem.fields ?? []) {
      const key = SERVER_FIELDS[f.field];
      if (key) fields[key] = f.message;
    }
    errors = fields;
    saveError = settingsProblemText(answer.problem);
    return;
  }
  saved = answer.data;
  draft = draftOf(answer.data);
  toast.success(m.saved);
}

function discard() {
  if (!saved) return;
  draft = draftOf(saved);
  errors = {};
  saveError = null;
}

async function choosePreset(next: BusinessType) {
  if (!business || next === business.preset) return;
  presetSaving = true;
  const result = await api.setPreset(next);
  presetSaving = false;
  if (!result.ok) {
    preset = business.preset;
    toast.error(settingsProblemText(result.problem));
    return;
  }
  businessStore.patch(business.id, { preset: result.data.preset });
  toast.success(m.business.presetSaved);
}

function toggleOrderType(type: (typeof ORDER_TYPES)[number], on: boolean) {
  if (!draft) return;
  const rest = draft.service_order_types.filter((t) => t !== type);
  draft.service_order_types = on ? [...rest, type] : rest;
}

function outletAdded(outlet: Outlet) {
  outlets = [...(outlets ?? []), outlet].sort((a, b) => a.code.localeCompare(b.code));
  toast.success(fill(m.outlets.form.created, { name: outlet.name }));
  void businessStore.load();
}

function outletSaved(outlet: Outlet) {
  outlets = (outlets ?? []).map((o) => (o.id === outlet.id ? outlet : o));
}

const threshold = $derived(draft ? rupiahInput(draft.cash_variance_note_threshold) : null);
const tabs = ["money", "payments", "discounts", "cashier", "receipt", "business", "outlets"] as const;
const tabLabel: Record<(typeof tabs)[number], string> = {
  money: m.tabs.money,
  payments: messages.paymentMethods.tab,
  discounts: messages.discountPresets.tab,
  cashier: m.tabs.cashier,
  receipt: m.tabs.receipt,
  business: m.tabs.business,
  outlets: m.tabs.outlets,
};
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px] pb-20">
  <PageHeader title={m.title} lead={m.lead} />

  {#if discountsOnly}
    <PresetsPanel api={presetsApi} />
  {:else if !isOwner}
    <Alert><AlertDescription>{m.ownerOnly}</AlertDescription></Alert>
  {:else if loadError}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {loadError}
        <Button size="sm" variant="outline" onclick={load}>{m.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else if !draft}
    <div class="grid gap-3" role="status" aria-label={m.loading}>
      <Skeleton class="h-9 w-full max-w-lg" />
      <Skeleton class="h-48 w-full rounded-xl" />
    </div>
  {:else}
    <Tabs bind:value={tab}>
      <div class="-mx-4 overflow-x-auto px-4 sm:mx-0 sm:px-0">
        <TabsList variant="line" class="min-w-max">
          {#each tabs as id (id)}
            <TabsTrigger value={id} class="data-[state=active]:border-primary" data-testid={`tab-${id}`}>{tabLabel[id]}</TabsTrigger>
          {/each}
        </TabsList>
      </div>

      <TabsContent value="money" class="grid gap-[14px] pt-2">
        <Panel title={m.money.taxTitle} description={m.money.taxLead}>
          <div class="grid gap-3 sm:max-w-xs">
            <Field label={m.money.taxRate} hint={m.money.taxRateHint} error={errors.tax_rate} inputmode="decimal" class="[&_input]:font-mono" bind:value={draft.tax_rate} data-testid="tax-rate" />
          </div>
          <div class="divide-y divide-border-2">
            <SwitchRow label={m.money.taxInclusive} hint={m.money.taxInclusiveHint} bind:checked={draft.tax_inclusive} />
            <SwitchRow label={m.money.taxIncludesService} bind:checked={draft.tax_includes_service} />
          </div>
        </Panel>
        <ChargesSection bind:draft {errors} />
        <Panel title={m.money.serviceTitle}>
          <div class="grid gap-3 sm:max-w-xs">
            <Field label={m.money.serviceRate} hint={m.money.serviceRateHint} error={errors.service_charge} inputmode="decimal" class="[&_input]:font-mono" bind:value={draft.service_charge} />
          </div>
          <fieldset class="grid gap-2">
            <legend class="mb-1 text-[13px] font-medium">{m.money.serviceTypes}</legend>
            <div class="flex flex-wrap gap-2">
              {#each ORDER_TYPES as type (type)}
                <label class="flex h-8 cursor-pointer items-center gap-2 rounded-md border border-input bg-card px-3 text-[13px] has-[:checked]:border-primary has-[:checked]:bg-brand-soft has-[:focus-visible]:shadow-ring">
                  <input
                    type="checkbox"
                    class="accent-[var(--primary)]"
                    checked={draft.service_order_types.includes(type)}
                    onchange={(e) => toggleOrderType(type, e.currentTarget.checked)}
                  />
                  {m.orderTypes[type]}
                </label>
              {/each}
            </div>
          </fieldset>
        </Panel>
        <Panel title={m.money.roundingTitle}>
          <div class="grid gap-3 sm:grid-cols-2 sm:max-w-lg">
            <Select label={m.money.roundingMode} error={errors.rounding_mode} bind:value={draft.rounding_mode}>
              {#each ROUNDING_MODES as mode (mode)}<option value={mode}>{m.money.modes[mode]}</option>{/each}
            </Select>
            <Select
              label={m.money.roundingUnit}
              error={errors.rounding_unit}
              disabled={draft.rounding_mode === "none"}
              value={String(draft.rounding_unit)}
              onchange={(e: Event & { currentTarget: HTMLSelectElement }) => {
                if (draft) draft.rounding_unit = Number(e.currentTarget.value) as Settings["rounding_unit"];
              }}
            >
              {#each ROUNDING_UNITS as unit (unit)}<option value={String(unit)}>{formatIDR(unit)}</option>{/each}
            </Select>
          </div>
        </Panel>
      </TabsContent>

      <TabsContent value="payments" class="grid gap-[14px] pt-2">
        <MethodsPanel api={methodsApi} />
        <MdrPanel api={methodsApi} />
      </TabsContent>

      <TabsContent value="discounts" class="grid gap-[14px] pt-2">
        <PresetsPanel api={presetsApi} />
      </TabsContent>

      <TabsContent value="cashier" class="grid gap-[14px] pt-2">
        <Panel title={m.cashier.ordersTitle}>
          <SwitchRow label={m.cashier.orderTypesEnabled} hint={m.cashier.orderTypesEnabledHint} bind:checked={draft.order_types_enabled} />
        </Panel>
        <Panel title={m.cashier.shiftTitle}>
          <div class="divide-y divide-border-2">
            <SwitchRow label={m.cashier.requireShift} bind:checked={draft.require_shift} />
            <SwitchRow label={m.cashier.blindClose} hint={m.cashier.blindCloseHint} bind:checked={draft.blind_close} />
          </div>
          <div class="grid gap-1 sm:max-w-xs">
            <Field
              label={m.cashier.varianceThreshold}
              hint={threshold !== null ? `${m.cashier.varianceThresholdHint} (${formatIDR(threshold)})` : m.cashier.varianceThresholdHint}
              error={errors.cash_variance_note_threshold}
              inputmode="numeric"
              class="[&_input]:font-mono"
              bind:value={draft.cash_variance_note_threshold}
            />
          </div>
        </Panel>
        <Panel title={m.cashier.lockTitle}>
          <div class="grid gap-3 sm:max-w-xs">
            <Field label={m.cashier.autoLock} hint={m.cashier.autoLockHint} error={errors.auto_lock_minutes} inputmode="numeric" class="[&_input]:font-mono" bind:value={draft.auto_lock_minutes} />
          </div>
        </Panel>
      </TabsContent>

      <TabsContent value="receipt" class="grid items-start gap-[14px] pt-2 lg:grid-cols-[minmax(300px,1fr)_minmax(0,1.4fr)]">
        <Panel title={m.receipt.title}>
          <div class="divide-y divide-border-2">
            <SwitchRow label={m.receipt.showLogo} bind:checked={draft.receipt_show_logo} />
            <SwitchRow label={m.receipt.showAddress} bind:checked={draft.receipt_show_address} />
            <SwitchRow label={m.receipt.showCashier} bind:checked={draft.receipt_show_cashier} />
            <SwitchRow label={m.receipt.showQr} bind:checked={draft.receipt_show_qr} />
            <SwitchRow label={m.receipt.autoPrint} bind:checked={draft.receipt_auto_print} />
          </div>
          <div class="border-t border-border-2" data-testid="receipt-reviews-setting"><ReviewsSwitch /></div>
          <ReceiptAdvanced bind:draft {errors} />
          <LogoField api={filesApi} bind:value={logoFileId} />
          <div class="grid gap-1.5">
            <label for="receipt-footer" class="text-[13px] font-medium">{m.receipt.footer}</label>
            <Textarea id="receipt-footer" rows={3} maxlength={MAX_FOOTER} aria-describedby="receipt-footer-note" bind:value={draft.receipt_footer} />
            <p id="receipt-footer-note" class="flex justify-between gap-3 text-xs {errors.receipt_footer ? 'text-destructive-text' : 'text-muted-foreground'}">
              <span>{errors.receipt_footer ?? m.receipt.footerHint}</span>
              <span class="num">{fill(m.receipt.footerCount, { n: [...draft.receipt_footer].length })}</span>
            </p>
          </div>
        </Panel>
        <ReceiptSettingsPreview
          options={draft}
          businessName={business?.name ?? ""}
          outletName={outlets?.[0]?.name}
          address={outlets?.[0]?.address}
          files={filesApi}
          {logoFileId}
        />
      </TabsContent>

      <TabsContent value="business" class="grid gap-[14px] pt-2">
        <Panel title={m.business.title} description={m.business.readOnly}>
          {#if business}
            <dl class="grid gap-x-6 gap-y-3 text-[14px] sm:grid-cols-3">
              <div class="grid gap-0.5"><dt class="text-[13px] text-muted-foreground">{m.business.name}</dt><dd class="font-medium">{business.name}</dd></div>
              <div class="grid gap-0.5">
                <dt class="text-[13px] text-muted-foreground">{m.business.plan}</dt>
                <dd><Badge variant={business.plan === "grow" ? "brand" : "secondary"}>{m.business.plans[business.plan]}</Badge></dd>
              </div>
              <div class="grid gap-0.5"><dt class="text-[13px] text-muted-foreground">{m.business.timezone}</dt><dd class="num">{business.timezone}</dd></div>
            </dl>
          {:else}
            <Skeleton class="h-10 w-full" />
          {/if}
        </Panel>
        <Panel title={messages.setupUi.entry.settingsTitle} description={messages.setupUi.entry.settingsLead}>
          <Button variant="outline" class="w-fit" href="/admin/atur-cepat?dari=pengaturan" data-testid="open-setup">{messages.setupUi.entry.settings}</Button>
        </Panel>
        <OutletProfile {api} {outlets} onsaved={outletSaved} />
        <Panel title={m.business.presetTitle} description={m.business.presetLead}>
          <TypePicker label={m.business.type} bind:value={preset} disabled={presetSaving || !business} onchange={choosePreset} />
          {#if presetSaving}<p class="text-[13px] text-muted-foreground" role="status">{m.business.presetSaving}</p>{/if}
        </Panel>
      </TabsContent>

      <TabsContent value="outlets" class="grid gap-[14px] pt-2">
        <Panel title={m.outlets.title} description={m.outlets.lead}>
          {#snippet action()}
            <Button size="sm" onclick={() => (outletOpen = true)} data-testid="add-outlet"><PlusIcon aria-hidden="true" />{m.outlets.add}</Button>
          {/snippet}
          {#if outletsError}
            <p class="text-[14px] text-destructive-text" role="alert">{outletsError}</p>
          {:else if outlets === null}
            <Skeleton class="h-24 w-full" />
          {:else if outlets.length === 0}
            <EmptyState icon={StorefrontIcon} title={m.outlets.empty} />
          {:else}
            <div class="overflow-x-auto rounded-lg border border-border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead class="w-24">{m.outlets.code}</TableHead>
                    <TableHead>{m.outlets.name}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {#each outlets as outlet (outlet.id)}
                    <TableRow data-testid="outlet-row">
                      <TableCell class="num font-medium">{outlet.code}</TableCell>
                      <TableCell>{outlet.name}</TableCell>
                    </TableRow>
                  {/each}
                </TableBody>
              </Table>
            </div>
          {/if}
          {#if business?.plan === "free"}
            <p class="text-[13px] text-muted-foreground">{m.outlets.freeLimit}</p>
          {/if}
        </Panel>
      </TabsContent>
    </Tabs>

    <!-- Save bar: only when something changed, on every tab so a change is never forgotten. -->
    {#if dirty}
      <div class="fixed inset-x-0 bottom-0 z-20 border-t border-border bg-card lg:left-[232px]" data-testid="save-bar">
        <div class="mx-auto flex max-w-[1200px] flex-wrap items-center justify-between gap-3 px-4 py-3 sm:px-6">
          <p class="text-[14px] text-foreground-2">{saveError ?? messages.shell.unsaved}</p>
          <div class="flex gap-2">
            <Button variant="outline" onclick={discard} disabled={saving}>{m.reset}</Button>
            <Button onclick={save} disabled={saving} data-testid="save-settings">{saving ? m.saving : m.save}</Button>
          </div>
        </div>
      </div>
    {:else if saveError}
      <Alert variant="destructive" role="alert"><AlertDescription>{saveError}</AlertDescription></Alert>
    {/if}
  {/if}
</main>

<OutletDialog bind:open={outletOpen} {api} oncreated={outletAdded} />
<ReauthDialog {reauth} lead={m.reauthLead} />
