// Types shared by the POS components (kept out of .svelte files so plain TS can import them).

/** One choice of a `SegmentedControl`. */
export interface SegmentOption<V extends string> {
  value: V;
  label: string;
  disabled?: boolean;
  /** Mono count after the label (DESIGN.md 3.2: "Antrean 3"). */
  count?: number;
}

/** Status colours of DESIGN.md section 2.3; always shown with a word. */
export type StatusTone = "neutral" | "accent" | "success" | "danger" | "info" | "warning";
