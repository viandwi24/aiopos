# apps/pos — Cashier app

Static SvelteKit (adapter-static, Svelte 5 runes) that runs fully offline, wrapped by Capacitor
for Android in `android/`. Also runs in a browser (iPad, laptop) without hardware printing.
Decision: `docs/decisions/0015-split-pos-and-web.md`. Scaffolded in Sprint 0.

## Rules

- Never call `fetch` here (checked). Reads come from the local store, writes go to the outbox via
  `@pos/sync`. The only network code is in `src/lib/api/`, used by `@pos/sync`.
- Look, tokens and sizes: `DESIGN.md` (sections 3 and 5: cashier, customer display, kiosk).
- Money math only through `@pos/contracts` (`computeOrder`). Display only through `formatIDR` from `@pos/ui`.
- Every screen works offline, or says clearly why it cannot (`docs/ux/ux-principles.md` section 5).
- No imports from `apps/web`. Shared code goes to `packages/`.
- UI text in Indonesian from the message files, never hard-coded in components.
- Service worker (`src/service-worker/`): a new version waits and shows the "Versi baru siap" banner; it never reloads on its own or deletes old caches while another tab still runs them. Test: `e2e/sw-update.spec.ts`.
- One active cashier tab per device (`src/lib/cashier/tab-lock.ts`, #132): the tab that holds the lock `pos-kasir-active` (Web Locks, BroadcastChannel where it is missing) runs the cashier; any other tab shows "Aplikasi sudah terbuka di tab lain" and "Pakai di tab ini", which takes the lock over. Print recovery, the print queue and sync start only after the lease, and stop (`Cashier.close()`, `PrintService.stop()`) when it is lost. Anything new that processes receipts or pushes in the background must start in `openCashier()`, behind the lease. Test: `e2e/one-tab.spec.ts`. Known edge: a receipt already on its way to the printer at the moment of takeover can print once more in the new tab.
- Bundle budget: 0.75 MB of JS+CSS, decoded bytes, measured on the INITIAL LOAD of the pairing screen and of `/kasir` (founder decision 2026-12-10), not on every file in the build; the service worker's precache of all chunks is reported, not budgeted. Test: `e2e/shell.spec.ts` "initial load budget". Modules and dialogs load their components lazily (`src/lib/cashier/components/lazy.svelte`: first use, then kept mounted).
  Cut of 2026-12-10 (`/kasir`: 923,810 B to 736,212 B decoded, headroom ~50 KB; pairing 437 KB): (1) `src/lib/toast.svelte.ts` loads svelte-sonner and its CSS on the first toast or 3 s after first paint (use `toast` from there, not from `@pos/ui/ui/sonner`; ~43 KB). (2) `vite.config.ts` plugin `pos-phosphor-weights` compiles each phosphor icon with only the weights used (regular everywhere, fill on CheckCircle, Flask, WarningCircle; using `weight="fill"` on another icon needs it added to `FILL_ICONS`) and drops the unused icon context (~85 KB). (3) `src/app.css` `@source not` lines keep Tailwind from scanning admin-only `@pos/ui` components (sidebar, table, tabs, card, ...; CSS 109 KB to 73 KB; remove a line when the cashier starts using that component). (4) `Lazy` waits 3 s before prefetching, so the prefetch is no longer counted by a fast run; cashier menu, void dialog and text prompt dialog are lazy. (5) messages `pasang` and `peran` are imported by their own screens (`#lib/messages/pasang.js`), not through `messages`. Still eager on purpose: Payment, Shift, PIN, engine, bills data layer, tailwind-merge and tailwind-variants (~70 KB, class-merge behaviour), bits-ui Dialog (~53 KB, used by Payment and Shift). Next candidates if the budget is hit again: bills and customers screens and messages (~40 KB), the QR and receipt preview of the paid screen (~17 KB).
- Target device: 8-inch Android tablet, 3 GB RAM (NFR-09). Test there, not only on a laptop.

## Layout (planned)

```
src/routes/            screens K-xx from docs/ux/screen-inventory.md
src/lib/cart/          cart state (.svelte.ts)
src/lib/api/           the only fetch; used by @pos/sync (and the pairing call, api/pair.ts)
src/lib/device/        what pairing keeps on the device: identity, token, revoked flag (local meta);
                       install.ts (iOS tab vs Home Screen gate on /pasang), persist.svelte.ts (persist() on every open,
                       shown on /perangkat), stale-queue-banner.svelte (sale waiting > 24 h; render with the engine status)
src/env.ts             PUBLIC_API_URL and PUBLIC_WEB_URL (digital receipt links), fixed at build time (Dockerfile build args)
                       VITE_POS_PRINTER_SIM=1 (optional build arg): simulated printer + receipt preview, no demo data
                       VITE_POS_BENCH=1 (optional build arg): hidden /bench/pin PIN speed page + worker; a release build has neither
src/lib/api/sync-transport.ts  SyncTransport for @pos/sync (device token read per request; 401 = revoked)
src/lib/sync/          apply.ts (server changes to local rows; the "settings" entity becomes the `settings` meta, no settings = no sale), runner.ts (engine + revoke handling)
src/lib/cashier/       engine (state machine), staff rows, idle lock (10 min), lockout per person (5 tries / 5 min)
src/lib/cashier/pin/   PIN check: PHC parser with bounds, argon2id (@noble/hashes) in a Web Worker behind PinVerifier, login
src/lib/modules/       modules this app ships (registry from @pos/ui/modules; example in example/)
android/               Capacitor project + Kotlin plugins (printer, drawer, scanner, SQLite)
e2e/                   Playwright flows F1–F12 from docs/ux/flows.md
```

## Read before touching

- Screens and flows: `docs/ux/screen-inventory.md`, `docs/ux/flows.md`
- Offline rules: `docs/architecture/offline-sync.md`
- Printing and pairing: `docs/architecture/devices-and-printing.md`, `docs/decisions/0009-capacitor-android-wrapper.md`
