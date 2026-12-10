# apps/pos/android — Capacitor wrapper

Kotlin plugins for Bluetooth/USB/LAN ESC/POS printing, cash drawer, barcode scanner and SQLite.
Created with spike C12 and C13 in Sprint 0 (`docs/decisions/0009-capacitor-android-wrapper.md`).

- Plugins expose small, typed methods; ESC/POS bytes are built in `@pos/ui` print, not in Kotlin.
- A failed print never fails a sale (`docs/specs/receipts.md`).
- Record every tested printer model in `docs/architecture/devices-and-printing.md` section 6.
