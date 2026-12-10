// Public entry of @pos/ui. Components are imported by path (`@pos/ui/ui/button`) so a screen only
// pulls what it uses; this file holds the helpers every consumer needs.

export { default as AmountPad } from "./pos/amount-pad.svelte";
export { default as Field } from "./pos/field.svelte";
// LunarPOS components and helpers built on top of the edmi components (not copied from edmi).
export { type FormatIDROptions, formatIDR } from "./pos/format.js";
export {
  type GalleryLabels,
  type NumpadLabels,
  type OptionGroupLabels,
  type ReceiptLabels,
  type StepperLabels,
  uiMessages,
} from "./pos/messages.js";
export { applyKey, digitsToAmount, type NumpadKey, type NumpadMode } from "./pos/numpad.js";
export { default as Numpad } from "./pos/numpad.svelte";
export { default as OptionGroup } from "./pos/option-group.svelte";
export { default as QtyStepper } from "./pos/qty-stepper.svelte";
export { default as ReceiptPreview } from "./pos/receipt-preview.svelte";
export { default as SegmentedControl } from "./pos/segmented-control.svelte";
export { default as StatusDot } from "./pos/status-dot.svelte";
export { default as TouchButton } from "./pos/touch-button.svelte";
export type { SegmentOption, StatusTone } from "./pos/types.js";
export type { WithElementRef, WithoutChild, WithoutChildren, WithoutChildrenOrChild } from "./utils.js";
export { cn } from "./utils.js";
