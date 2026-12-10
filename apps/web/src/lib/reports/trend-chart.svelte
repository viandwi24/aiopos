<script lang="ts">
// Net sales per day (CORE-31 summary `series`) as an inline SVG line with a zero line and a dot per day. Hovering
// or focusing a dot names the day, its net sales and orders. For screen readers the whole chart is one image whose
// label lists the first, the highest and the last day.
import { formatIDR } from "@pos/ui";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { count, day } from "./format.js";
import { type SalesDay, trendOf } from "./trend.js";

let { series, testid }: { series: readonly SalesDay[]; testid?: string } = $props();

const W = 600;
const H = 160;
const t = messages.reports.summary.trend;
const trend = $derived(trendOf(series, W, H));
let active = $state<number | null>(null);
const shown = $derived(active === null ? null : (trend.points[active] ?? null));
const best = $derived(
  trend.points.reduce<(typeof trend.points)[number] | null>(
    (a, p) => (a === null || p.value > a.value ? p : a),
    null,
  ),
);
const label = $derived(
  trend.points.length === 0
    ? t.title
    : fill(t.label, {
        days: String(trend.points.length),
        best: best ? `${day(best.date)} ${formatIDR(best.value)}` : "",
        last: `${day(trend.points.at(-1)?.date)} ${formatIDR(trend.points.at(-1)?.value ?? 0)}`,
      }),
);
</script>

<figure class="grid gap-2" data-testid={testid}>
  <svg viewBox={`-6 -6 ${W + 12} ${H + 12}`} class="h-40 w-full overflow-visible" role="img" aria-label={label}>
    <line x1="0" x2={W} y1={trend.zeroY} y2={trend.zeroY} stroke="var(--border)" stroke-width="1" />
    {#if trend.line}
      <path d={trend.line} fill="none" stroke="var(--chart-1)" stroke-width="2" stroke-linejoin="round" vector-effect="non-scaling-stroke" />
    {/if}
    {#each trend.points as p, i (p.date)}
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <circle
        cx={p.x}
        cy={p.y}
        r={active === i ? 5 : 3}
        fill={p.value < 0 ? "var(--destructive)" : "var(--chart-1)"}
        onmouseenter={() => (active = i)}
        onmouseleave={() => (active = null)}
        aria-hidden="true"
      ><title>{`${day(p.date)}: ${formatIDR(p.value)} · ${fill(t.orders, { n: count(p.orders) })}`}</title></circle>
    {/each}
  </svg>
  <figcaption class="flex flex-wrap justify-between gap-2 text-xs text-muted-foreground">
    <span>{day(trend.points[0]?.date)}</span>
    {#if shown}
      <span class="num text-foreground" aria-live="polite">{day(shown.date)} · {formatIDR(shown.value)} · {fill(t.orders, { n: count(shown.orders) })}</span>
    {:else if best && best.value > 0}
      <span class="num">{fill(t.peak, { day: day(best.date), amount: formatIDR(best.value) })}</span>
    {/if}
    <span>{day(trend.points.at(-1)?.date)}</span>
  </figcaption>
</figure>
