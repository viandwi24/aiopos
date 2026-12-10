<script lang="ts">
// Status with a dot and a word (DESIGN.md sections 1.4 and 3.8): colour never stands alone. `chip` adds the status
// background and border; `plain` is the dot and coloured text only (headers, phone rows).
import { cn } from "../utils.js";
import type { StatusTone } from "./types.js";

type Props = {
  tone: StatusTone;
  label: string;
  /** Small text after the label, e.g. a count or a time (mono). */
  detail?: string;
  variant?: "chip" | "plain";
  class?: string;
  /** Live region for indicators that change by themselves (sync). */
  live?: boolean;
  "data-testid"?: string;
};

let { tone, label, detail, variant = "chip", class: className, live = false, ...rest }: Props = $props();

const chip: Record<StatusTone, string> = {
  neutral: "border-border bg-background text-foreground-2",
  accent: "border-brand-soft-border bg-brand-soft text-brand-text",
  success: "border-success-border bg-success-soft text-success-text",
  danger: "border-transparent bg-destructive-soft text-destructive-text",
  info: "border-info-border bg-info-soft text-info-text",
  warning: "border-transparent bg-warning-soft text-warning-text",
};
const plain: Record<StatusTone, string> = {
  neutral: "text-foreground-2",
  accent: "text-brand-text",
  success: "text-success-text",
  danger: "text-destructive-text",
  info: "text-info-text",
  warning: "text-warning-text",
};
</script>

<span
  data-slot="status-dot"
  data-tone={tone}
  role={live ? "status" : undefined}
  class={cn(
    "inline-flex items-center gap-1.5 text-[12px] font-medium whitespace-nowrap",
    variant === "chip" ? cn("rounded-sm border px-2 py-0.5", chip[tone]) : plain[tone],
    className,
  )}
  {...rest}
>
  <span aria-hidden="true" class="size-1.5 shrink-0 rounded-full bg-current"></span>
  <span>{label}</span>
  {#if detail}<span class="num font-normal opacity-90">{detail}</span>{/if}
</span>
