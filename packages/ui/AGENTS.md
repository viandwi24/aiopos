# packages/ui

Design tokens (CSS variables), edmi-ui components copied in, our own POS components (`TouchButton`,
`Field`, `Numpad`), `formatIDR`, a component gallery, and (once its PR lands) the ESC/POS command builder
(`print/`).

- Visual language, tokens and components: `DESIGN.md`. Behaviour rules: `docs/ux/ux-principles.md`
  (touch size 48 px, plain words). Tokens live in `src/tokens.css`; the variable names are the table in
  `DESIGN.md` section 2.8 (ADR-0018). Change both in the same PR; `src/tokens.test.ts` fails otherwise.
- Tailwind v4 with edmi-ui components. Components take tokens, not hard-coded colours.
- `src/lib/components/ui/*` is vendored edmi-ui (pinned, owned by us). How it was copied and every local
  change: `EDMI.md`. Keep that list complete when you edit a vendored file. Biome does not lint these files.
- Our own components live in `src/lib/pos/` (touch heights 48 / 56 / 72 px written in px, because the page
  root font size is 14 px and `h-12` would give 42 px).
- Default words of shared components are in `src/lib/pos/messages.ts` (`uiMessages`). Apps may pass their own
  `labels`. The gallery (`@pos/ui/gallery`, shown at `/contoh` in both apps) uses those defaults; do not copy its
  texts into app message files.
- Tests: `bun run test` (needs `--conditions browser`; `test/setup.ts` compiles Svelte for Bun).
- `formatIDR` is the only way money is shown: `Rp12.500` (no space), no decimals, in the mono font.
- Fonts ship as local files (Instrument Sans, JetBrains Mono, Sora); no runtime Google Fonts.
- ESC/POS output is tested as bytes against golden files, so receipts never change silently.
- Print flow (ADR-0019): `renderReceipt` makes bytes, `PrintQueue` keeps jobs and retries, `PrintTransport` is the
  connection, `MockPrinter` is the test one. The drawer is its own job, so a receipt retry never opens it again, and an old pulse expires
  instead of firing late.
- `modules/` (`@pos/ui/modules`): the UI slot registry (`ModuleRegistry`, `<Slot>`). A module adds a lazy component to a slot the core defines; modules that are off are never imported. Each app builds its registry (`apps/*/src/lib/modules`) and calls `setModuleRegistry` in its layout.
