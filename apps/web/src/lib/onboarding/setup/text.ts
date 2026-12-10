// Resolves a message path such as "setup.modules.fnb_tables.question" against the Indonesian messages.
import { messages } from "../../messages/index.js";

/** The text at a dotted path; an unknown path gives the path itself so a missing text is visible, not blank. */
export function setupText(path: string): string {
  let node: unknown = messages;
  for (const part of path.split(".")) {
    if (typeof node !== "object" || node === null || !(part in node)) return path;
    node = (node as Record<string, unknown>)[part];
  }
  return typeof node === "string" ? node : path;
}
