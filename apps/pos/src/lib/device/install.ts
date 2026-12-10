// Is this tablet running the app the way it must on iPad/iPhone (issue #128)?
//
// WebKit deletes all data of a site that was not opened for 7 days, but only for tabs of Safari. A web app on the
// Home Screen has its own counter, and `navigator.storage.persist()` can be granted there. So on iOS and iPadOS the
// pairing screen asks for the Home Screen first; pairing in a tab would put the sales where they can disappear.

export interface InstallEnv {
  userAgent: string;
  /** `navigator.maxTouchPoints`: iPadOS 13+ says "Macintosh" in the user agent and is told apart by its touch screen. */
  maxTouchPoints: number;
  /** Opened from the Home Screen: `navigator.standalone` (Safari) or `display-mode: standalone`. */
  standalone: boolean;
  /** `window.Capacitor` is present only inside the Android wrapper. */
  native: boolean;
}

/** iPhone, iPad, iPod, and iPadOS posing as a Mac. */
export function isIosBrowser(env: Pick<InstallEnv, "userAgent" | "maxTouchPoints">): boolean {
  if (/iPhone|iPad|iPod/.test(env.userAgent)) return true;
  return /Macintosh/.test(env.userAgent) && env.maxTouchPoints > 1;
}

/** True when pairing must wait: an iOS browser tab, not the Home Screen. */
export function needsHomeScreen(env: InstallEnv): boolean {
  return !env.native && isIosBrowser(env) && !env.standalone;
}

export function currentInstallEnv(): InstallEnv {
  const nav = globalThis.navigator as (Navigator & { standalone?: boolean }) | undefined;
  const media = globalThis.matchMedia?.("(display-mode: standalone)")?.matches ?? false;
  return {
    userAgent: nav?.userAgent ?? "",
    maxTouchPoints: nav?.maxTouchPoints ?? 0,
    standalone: nav?.standalone === true || media,
    native:
      (globalThis as { Capacitor?: { isNativePlatform?: () => boolean } }).Capacitor?.isNativePlatform?.() ===
      true,
  };
}
