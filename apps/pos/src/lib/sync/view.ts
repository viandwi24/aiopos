// What the always-visible sync indicator says (CORE-33 rule 2, docs/ux/ux-principles.md section 5): one word, a tone,
// and a short detail. Pure, so the rules are tested without a screen. Colour is never the only signal.

import type { SyncStatus } from "@pos/sync";
import type { StatusTone } from "@pos/ui";
import { fill, messages } from "../messages/index.js";

const m = messages.kasir.sync;

export interface SyncView {
  tone: StatusTone;
  /** The word on the indicator. */
  label: string;
  /** Longer sentence for the indicator's title and the details dialog. */
  sentence: string;
}

/** Null while this device has nothing to sync with (demo build, not paired). */
export function syncView(s: SyncStatus | null): SyncView | null {
  if (!s) return null;
  if (s.needsReview > 0) {
    return { tone: "danger", label: fill(m.review, { count: s.needsReview }), sentence: m.sentences.review };
  }
  if (!s.online) {
    return s.pending > 0
      ? {
          tone: "warning",
          label: fill(m.offlinePending, { count: s.pending }),
          sentence: m.sentences.offlinePending,
        }
      : { tone: "neutral", label: m.offline, sentence: m.sentences.offline };
  }
  if (s.pending > 0) {
    return s.stalled
      ? { tone: "warning", label: fill(m.pending, { count: s.pending }), sentence: m.sentences.stalled }
      : { tone: "accent", label: fill(m.pending, { count: s.pending }), sentence: m.sentences.pending };
  }
  return { tone: "success", label: m.synced, sentence: m.sentences.synced };
}
