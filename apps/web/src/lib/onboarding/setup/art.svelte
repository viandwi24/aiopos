<script lang="ts">
// One decorative illustration of the quick-setup wizard (DESIGN.md 3.16, docs/design/illustrations.md). Shows the image
// file when it exists in assets/illustrations, otherwise a bg-brand-soft box with a Phosphor icon. Both have the same
// fixed aspect ratio, so nothing jumps when an image arrives. Always alt="" (the meaning is in the text next to it).
import { ART_ICON_COMPONENTS } from "./art-icons.js";
import { artKey, FALLBACK_ICON } from "./art-keys.js";

interface Props {
  /** Key from art-keys.ts, e.g. "module-fnb-tables". */
  key: string;
  /** "h": full width at the key's own ratio (16:9 for h keys, 1:1 for s keys); "s": full width 1:1; number: a square of that many px (centre crop of a 16:9 image). */
  size?: "h" | "s" | number;
  /** True for the first visible image of a screen: no lazy loading. */
  eager?: boolean;
  class?: string;
}

let { key, size = "h", eager = false, class: className = "" }: Props = $props();

// Images that exist at build time: webp/png under assets/illustrations. Empty folders give an empty map.
const FILES = import.meta.glob("/src/lib/assets/illustrations/**/*.{webp,png}", {
  eager: true,
  query: "?url",
  import: "default",
}) as Record<string, string>;

const BASE = "/src/lib/assets/illustrations/";

const entry = $derived(artKey(key));
/** Large file is <key>.webp, small file is <key>-sm.webp (widths in assets/illustrations/README.md). */
const large = $derived(
  entry
    ? (FILES[`${BASE}${entry.folder}/${entry.key}.webp`] ?? FILES[`${BASE}${entry.folder}/${entry.key}.png`])
    : undefined,
);
const small = $derived(entry ? FILES[`${BASE}${entry.folder}/${entry.key}-sm.webp`] : undefined);
const widths = $derived(entry?.shape === "h" ? { large: 1280, small: 640 } : { large: 512, small: 256 });
const srcset = $derived(large && small ? `${small} ${widths.small}w, ${large} ${widths.large}w` : undefined);

const square = $derived(typeof size === "number" || size === "s" || entry?.shape === "s");
const ratio = $derived(square ? "1 / 1" : "16 / 9");
const boxStyle = $derived(
  `aspect-ratio: ${ratio};` + (typeof size === "number" ? ` width: ${size}px;` : " width: 100%;"),
);
const sizes = $derived(
  typeof size === "number"
    ? `${size}px`
    : size === "s" || entry?.shape === "s"
      ? "160px"
      : "(min-width: 640px) 480px, 100vw",
);
const Icon = $derived(
  ART_ICON_COMPONENTS[entry?.icon ?? FALLBACK_ICON] ?? ART_ICON_COMPONENTS[FALLBACK_ICON],
);
const iconSize = $derived(
  typeof size === "number" ? Math.max(16, Math.round(size * 0.45)) : entry?.shape === "s" ? 40 : 48,
);
</script>

<div class="shrink-0 overflow-hidden rounded-lg bg-brand-soft {className}" style={boxStyle} aria-hidden="true">
  {#if large}
    <img
      class="block h-full w-full object-cover"
      src={large}
      {srcset}
      {sizes}
      alt=""
      loading={eager ? "eager" : "lazy"}
      decoding="async"
      draggable="false"
    />
  {:else}
    <div class="flex h-full w-full items-center justify-center text-brand-text">
      <Icon size={iconSize} weight="duotone" />
    </div>
  {/if}
</div>
