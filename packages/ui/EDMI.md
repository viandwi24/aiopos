# edmi-ui in this repo

Components under `src/lib/components/ui/` are **copied in** from edmi-ui (shadcn-svelte registry) and then
owned by us. They are pinned; nothing updates by itself.

| | |
|---|---|
| Registry | `@edmi-ui/registry-svelte` **0.7.0** (file contents identical to the live registry; checked 2026-12-08) |
| CLI | `shadcn-svelte@1.8.2` |
| Source | https://github.com/viandwi24/edmi-ui (MIT, see `licenses/` and `THIRD_PARTY_NOTICES.md`) |
| Added | button, input, input-group, textarea, card, dialog, sheet, tabs, toggle, toggle-group, badge, alert, table, separator, skeleton, tooltip, kbd, empty, stat-tile, sidebar, sonner, elevation |
| Icons | Phosphor (`phosphor-svelte`), imported per icon (`phosphor-svelte/lib/X`) |

## How the copy was made

1. Scratch SvelteKit project with `bunx shadcn-svelte@1.8.2 init`, then `add` of the list above from the
   edmi registry (`edmi.json`).
2. The generated files were copied to `src/lib/components` and `src/lib/hooks`.
3. `bun run edmi:rewrite` (`packages/ui/scripts/edmi-rewrite.ts`) rewrites the `$lib/...` imports to relative paths,
   because SvelteKit 3 has no `$lib` alias and a package cannot rely on one.
4. `src/lib/utils.ts` is the stock shadcn one (`cn`, `WithElementRef`, ...); the registry one imports a
   helper we do not ship.

## Local changes (keep this list complete)

- Imports rewritten to relative paths (step 3).
- `sonner.svelte`: `mode-watcher` removed and `theme="light"`; DESIGN.md has no dark mode.
- Default texts translated: "Close" is "Tutup" (dialog, sheet), the sidebar toggle is "Buka atau tutup sidebar", the
  sidebar sheet title is "Menu". Apps still pass their own texts from the message files where a screen needs it.
- Fonts and tokens are **not** taken from `@edmi-ui/tokens` (its `fonts.css` loads Google Fonts).
  `src/tokens.css` is ours, with the three `.woff2` files in `src/fonts/` (basic Latin only; other letters use the system font).

## Updating

Re-run the steps above against the new registry version in a scratch project, diff against `src/lib`,
port what we want, and change the pin in this table in the same PR.

## Tokens (strategy (a))

`src/tokens.css` puts DESIGN.md section 2 values into the variables edmi already reads. The header of
that file lists every renamed token (DESIGN `accent` is `--primary`; edmi `--accent` stays a neutral
hover surface). The decision is ADR-0018. `src/tokens.test.ts` checks that every value equals the table in
`DESIGN.md` section 2.8, the contrast of every text pair (4.5:1) and of the focus ring (3:1), and that no
remote URL or missing font file slipped in.

Elevation (`elevation="raised"`, bevel/sunken) is an edmi feature that DESIGN.md does not use. The default is
flat; do not set it in product screens.

## Use

```css
/* app.css of an app */
@import "tailwindcss";
@import "@pos/ui/tokens.css";
@source "../../../packages/ui/src";
```

```svelte
<script lang="ts">
  import { Button } from "@pos/ui/ui/button";
</script>
```
