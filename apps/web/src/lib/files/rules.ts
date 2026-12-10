// What the browser checks before sending an image. The server decides again from the bytes (JPEG and PNG only,
// size limit, quota); these checks only save a round trip and say it in Indonesian.

export const ALLOWED_TYPES = ["image/jpeg", "image/png"] as const;
/** The server's default per-file limit (STORAGE_MAX_BYTES). The real limit comes from `GET /storage/usage`. */
export const DEFAULT_MAX_BYTES = 2 * 1024 * 1024;

export type ImageProblem = "type" | "tooLarge";

/** null when the file may be sent. The declared type is a hint only: the server reads the bytes. */
export function checkImage(
  file: { type: string; size: number },
  maxBytes = DEFAULT_MAX_BYTES,
): ImageProblem | null {
  if (!(ALLOWED_TYPES as readonly string[]).includes(file.type)) return "type";
  if (file.size > maxBytes) return "tooLarge";
  return null;
}

/** "2 MB", "512 KB": for the hint under the picker and the storage page. */
export function formatBytes(bytes: number): string {
  if (bytes >= 1024 * 1024 * 1024) return `${trim(bytes / 1024 ** 3)} GB`;
  if (bytes >= 1024 * 1024) return `${trim(bytes / 1024 ** 2)} MB`;
  if (bytes >= 1024) return `${trim(bytes / 1024)} KB`;
  return `${bytes} B`;
}

function trim(n: number): string {
  return n >= 100 ? String(Math.round(n)) : String(Math.round(n * 10) / 10).replace(".", ",");
}

/** Whole percent of the quota in use, never above 100. */
export function usedPercent(used: number, quota: number): number {
  if (quota <= 0) return 0;
  return Math.min(100, Math.floor((used / quota) * 100));
}
