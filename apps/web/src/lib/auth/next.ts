const BASE = "http://app.invalid";

/** Where to go after signing in. Only a path inside this app counts; anything else falls back. */
export function safeNext(next: string | null | undefined, fallback = "/admin"): string {
  if (!next?.startsWith("/")) return fallback;
  // Parse it the way the browser will: tabs and newlines are dropped and "\" counts as "/".
  // Some spellings do not parse at all ("//", "/\t//"); they are refused like any other.
  let url: URL;
  try {
    url = new URL(next, BASE);
  } catch {
    return fallback;
  }
  if (url.origin !== BASE) return fallback;
  // The sign-in page itself would loop.
  if (url.pathname === "/masuk") return fallback;
  return url.pathname + url.search + url.hash;
}
