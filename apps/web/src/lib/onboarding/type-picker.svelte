<script lang="ts">
// The four business types / cashier presets (CORE-02) as a radio group of cards. Used by "Buat usaha" and
// by the preset setting. Native radios, so arrow keys move between them.
import { cn } from "@pos/ui";
import DotsThreeOutlineIcon from "phosphor-svelte/lib/DotsThreeOutline";
import ForkKnifeIcon from "phosphor-svelte/lib/ForkKnife";
import ScissorsIcon from "phosphor-svelte/lib/Scissors";
import StorefrontIcon from "phosphor-svelte/lib/Storefront";
import type { Component } from "svelte";
import { messages } from "#lib";
import { BUSINESS_TYPES, type BusinessType } from "./rules.js";

let {
  value = $bindable(""),
  label,
  error,
  disabled = false,
  onchange,
}: {
  value?: BusinessType | "";
  label: string;
  error?: string;
  disabled?: boolean;
  onchange?: (type: BusinessType) => void;
} = $props();

const t = messages.onboarding.business.types;
const icons: Record<BusinessType, Component<{ class?: string }>> = {
  fnb: ForkKnifeIcon,
  retail: StorefrontIcon,
  service: ScissorsIcon,
  other: DotsThreeOutlineIcon,
};
const uid = $props.id();
</script>

<fieldset class="grid gap-1.5" aria-describedby={error ? `${uid}-error` : undefined}>
  <legend class="mb-1.5 text-[13px] font-medium">{label}</legend>
  <div class="grid gap-2 sm:grid-cols-2">
    {#each BUSINESS_TYPES as type (type)}
      {@const Icon = icons[type]}
      {@const checked = value === type}
      <label
        class={cn(
          "relative flex cursor-pointer items-start gap-3 rounded-lg border bg-card p-3 transition-colors has-[:focus-visible]:shadow-ring",
          checked ? "border-primary bg-brand-soft" : "border-input hover:bg-surface-sunken",
          disabled && "cursor-not-allowed opacity-60",
        )}
        data-testid="type-option"
      >
        <input
          type="radio"
          class="sr-only"
          name={uid}
          value={type}
          aria-label={t[type].label}
          {checked}
          {disabled}
          onchange={() => {
            value = type;
            onchange?.(type);
          }}
        />
        <span
          class={cn("grid size-8 shrink-0 place-items-center rounded-md", checked ? "bg-primary text-primary-foreground" : "bg-secondary text-foreground-2")}
          aria-hidden="true"
        >
          <Icon class="size-4" />
        </span>
        <span class="grid gap-0.5">
          <span class="text-[14px] font-medium">{t[type].label}</span>
          <span class="text-[13px] text-muted-foreground">{t[type].about}</span>
        </span>
      </label>
    {/each}
  </div>
  {#if error}<p id={`${uid}-error`} class="text-xs text-destructive-text" role="alert">{error}</p>{/if}
</fieldset>
