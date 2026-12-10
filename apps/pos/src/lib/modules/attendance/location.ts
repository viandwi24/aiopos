// Location check of the attendance screen (PAR-14, docs/specs/modules/staff-attendance.md "Lokasi"). Privacy: the
// tablet measures the distance to its own outlet and sends only that whole number of metres. The staff member's
// coordinates are read for one comparison, never stored on the tablet and never sent. No permission, no outlet
// coordinates, or no fix in time means "not checked": the clock is never blocked by it.

import type { SettingsRow } from "./rows.js";

export interface Point {
  lat: number;
  lng: number;
}

const EARTH_M = 6_371_000;
const rad = (deg: number) => (deg * Math.PI) / 180;

/** Great-circle distance in whole metres (haversine). */
export function distanceM(a: Point, b: Point): number {
  const dLat = rad(b.lat - a.lat);
  const dLng = rad(b.lng - a.lng);
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(rad(a.lat)) * Math.cos(rad(b.lat)) * Math.sin(dLng / 2) ** 2;
  return Math.round(2 * EARTH_M * Math.asin(Math.min(1, Math.sqrt(h))));
}

/** The outlet coordinates this tablet was told about, or null when the outlet has none. */
export function outletPoint(rows: ReadonlyArray<SettingsRow>): Point | null {
  const s = rows.find((r) => !r.archived_at);
  if (!s || s.outlet_latitude == null || s.outlet_longitude == null) return null;
  return { lat: s.outlet_latitude, lng: s.outlet_longitude };
}

/** Where the tablet is now, or null (no permission, no fix, timeout). */
export type Locator = () => Promise<Point | null>;

/** The browser's geolocation as a Locator; resolves null instead of throwing. */
export function browserLocator(timeoutMs = 5000): Locator {
  return () =>
    new Promise((resolve) => {
      if (typeof navigator === "undefined" || !("geolocation" in navigator)) return resolve(null);
      navigator.geolocation.getCurrentPosition(
        (p) => resolve({ lat: p.coords.latitude, lng: p.coords.longitude }),
        () => resolve(null),
        { enableHighAccuracy: true, timeout: timeoutMs, maximumAge: 30_000 },
      );
    });
}

/** Distance to the outlet in whole metres, or null when it cannot be checked. */
export async function measure(rows: ReadonlyArray<SettingsRow>, locate: Locator): Promise<number | null> {
  const outlet = outletPoint(rows);
  if (!outlet) return null;
  const here = await locate();
  return here ? distanceM(here, outlet) : null;
}
