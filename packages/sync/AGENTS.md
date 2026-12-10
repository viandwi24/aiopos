# packages/sync

Client offline engine: local store (SQLite on Android, IndexedDB in browsers), mutation outbox,
push, pull with `change_log` cursor, bootstrap, clock skew. Scaffolded in Sprint 0.

Done so far (#12): the `LocalStore` interface (`src/types.ts`, no delete on purpose), the IndexedDB
implementation with the outbox (`src/indexeddb.ts`), client UUIDv7 (`src/uuid.ts`), and the two browser
guards in `src/durability.ts` (ask for persistent storage; detect a database the browser threw away, using a
marker in localStorage).
Done (#23): the sync engine (`src/engine.ts`: push, pull with cursor, resumable bootstrap, clock skew, leave
guard, lost-database handling), the indicator rules (`src/status.ts`), the transport interface
(`src/transport.ts`). Not yet: the app transport over `@pos/contracts`, SQLite. A new store must pass `src/store.contract.ts`.

Why the guards exist: Chromium can delete a whole IndexedDB after a forced kill (measured in PR #58; decision on
issue #12). Quick push and the unsent-count warning belong to the sync indicator (#23). Call
`requestPersistentStorage()` and `markInstalled()` when the device is installed, and `checkLocalData()` before the
first read at every start: `lost` means show a message and bootstrap again, never start silently empty.

Checks: `bun run check` (tsc + bun test with fake-indexeddb); `bun run e2e` (headless Chromium: 500-order
benchmark, and a SIGKILL of the browser process in the middle of saving sales).

The rules are in `docs/architecture/offline-sync.md` and are not negotiable:

- Local write and outbox insert happen in one local transaction.
- Unsynced data is never deleted from the device, not even on logout or app update.
- Mutations are idempotent by their client UUIDv7; retries are safe.
- A new mutation type needs: doc table row, OpenAPI enum value, server handler, simulation test.
  Use the `add-mutation` skill.
