// What kind of device this is, for the pairing request (`platform` in POST /v1/devices/pair).

export type DevicePlatform = "android" | "ios_web" | "desktop_web" | "web";

interface Env {
  userAgent: string;
  /** `window.Capacitor`: present only inside the Android wrapper (docs/decisions/0009). */
  capacitor?: { isNativePlatform?: () => boolean } | undefined;
}

export function detectPlatform(env: Env): DevicePlatform {
  if (env.capacitor?.isNativePlatform?.()) return "android";
  const ua = env.userAgent;
  // iPadOS 13+ says "Macintosh" with touch support; treating it as desktop is the safe wrong answer
  // (the server only uses this to label the device).
  if (/iPhone|iPad|iPod/.test(ua)) return "ios_web";
  if (/Android|Mobile/.test(ua)) return "web";
  return "desktop_web";
}

export function currentPlatform(): DevicePlatform {
  return detectPlatform({
    userAgent: globalThis.navigator?.userAgent ?? "",
    capacitor: (globalThis as { Capacitor?: Env["capacitor"] }).Capacitor,
  });
}
