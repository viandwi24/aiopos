// Build-time rewrite of phosphor-svelte icons (used by vite.config.ts, checked by phosphor-weights.test.ts).
// phosphor-svelte ships every icon in six weights (thin, light, regular, bold, fill, duotone) behind a runtime switch
// plus an icon context. The cashier uses "regular" (the default) everywhere and "fill" on the icons below, and a weight
// is always a string literal in our code, so every other path and the context nobody sets are dropped at compile time
// (~85 KB of the initial load).

/** The only icons drawn with weight="fill". Using it on another icon means adding it here (a test enforces it). */
export const FILL_ICONS = ["CheckCircle", "Flask", "WarningCircle"];

/** Rewrites one generated icon component; throws when the phosphor-svelte source no longer has the expected shape. */
export function rewriteIcon(code: string, iconName: string): string {
  const chain = /\{#if weight === "bold"\}([\s\S]*?)\{:else\}/.exec(code);
  if (!chain)
    throw new Error(
      `pos-phosphor-weights: ${iconName}: weight switch not found; phosphor-svelte changed format`,
    );
  // ["", w1, body1, w2, body2, ...]: the path markup of each weight.
  const parts = `{#if weight === "bold"}${chain[1]}`.split(/\{(?:#if|:else if) weight === "(\w+)"\}/);
  const paths = new Map<string, string>();
  for (let i = 1; i < parts.length; i += 2) paths.set(parts[i] as string, (parts[i + 1] as string).trim());
  const regular = paths.get("regular");
  const fill = FILL_ICONS.includes(iconName) ? paths.get("fill") : undefined;
  if (!regular || (FILL_ICONS.includes(iconName) && !fill))
    throw new Error(
      `pos-phosphor-weights: ${iconName}: regular or fill path missing; phosphor-svelte changed format`,
    );
  return `<script>
  let { children, weight = "regular", color = "currentColor", size = "1em", mirrored = false, ...attrs } = $props();
</script>

<svg xmlns="http://www.w3.org/2000/svg" role="img" width={size} height={size} fill={color} transform={mirrored ? "scale(-1, 1)" : undefined} viewBox="0 0 256 256" {...attrs}>
  {#if children}{@render children()}{/if}
  <rect width="256" height="256" fill="none" />
  ${fill !== undefined ? `{#if weight === "fill"}${fill}{:else}${regular}{/if}` : regular}
</svg>
`;
}

/** Vite id of a generated icon component, or null for any other file (IconContext.svelte, ...). */
export function iconName(id: string, code: string): string | null {
  const m = /phosphor-svelte\/lib\/([^/]+?)(?:Icon)?\.svelte$/.exec(id);
  return m && code.includes("GENERATED FILE") ? (m[1] as string) : null;
}
