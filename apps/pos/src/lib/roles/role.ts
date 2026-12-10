// Device roles (PKG-02, docs/specs/device-roles.md): which screen a paired device boots into. The role comes from the
// server with the pairing answer and is kept with the device identity; a device paired before roles existed has none
// and is a cashier. No imports: the cashier types and the entry rule both use this.

export type DeviceRole = "cashier" | "customer_display" | "queue_display" | "kiosk";

const ROLES: ReadonlyArray<DeviceRole> = ["cashier", "customer_display", "queue_display", "kiosk"];

/** The screen of each role (all full screen, in apps/pos/src/routes). */
export const ROLE_PATH = {
  cashier: "/kasir",
  customer_display: "/layar-pelanggan",
  queue_display: "/layar-antrean",
  kiosk: "/kios",
} as const satisfies Record<DeviceRole, string>;

export type RolePath = (typeof ROLE_PATH)[DeviceRole];

/** A role from the server, or `cashier` for anything else (an old identity, an unknown word). */
export function parseRole(v: unknown): DeviceRole {
  return ROLES.find((r) => r === v) ?? "cashier";
}

export function rolePath(role: DeviceRole | undefined): RolePath {
  return ROLE_PATH[role ?? "cashier"];
}

/** Local meta key of a kiosk's exit PIN hash, written at pairing (docs/specs/device-roles.md). */
export const META_EXIT_PIN = "kiosk.exit_pin_hash";
