/**
 * Public API of the quick-setup engine (CORE-37, ONB-2). Pure functions, no Svelte, no network. Stable signatures:
 *
 *   SUBTYPES: readonly SubtypeInfo[]                       // 16 shop kinds, in display order: {key, preset, labelKey, art, defaultSelling}
 *   presetOf(subtype): Preset
 *   orderedSubtypes(registerPreset?: Preset): SubtypeInfo[] // kinds of the sign-up preset first
 *   defaultSelling(subtype): SellingWay[]
 *   sellingOptions(preset): SellingWay[]                    // chips of step 3 for a preset
 *   starterCategories(subtype): string[]
 *   MODULE_SETUPS: Record<string, ModuleSetup>             // one entry per registered module (modules/<key>.ts)
 *   fitOf(subtype, moduleKey): Fit                          // table "Peta jenis toko ke modul"
 *   pickCards(answers: SetupAnswers, modules: SetupModule[]): { main: SetupCard[]; more: SetupCard[] }
 *   defaultModuleAnswers(cards: SetupCard[]): Record<string, ModuleAnswer>   // preselect -> "yes" with default inputs
 *   setModuleAnswer(answers, key, answer, modules): SetupAnswers  // "later" also lowers modules that depend on it
 *   suggestedAnswers(subtype, current): SetupAnswers        // defaults of every step for "Pakai saran dan selesai" (selling chips, starter categories; no module answered)
 *   emptyAnswers(current?: CurrentState, subtype?: BusinessSubtype): SetupAnswers
 *   validateTax(tax: TaxAnswer): { ok: boolean; errors: Partial<Record<"taxPercent"|"servicePercent", true>>; needsNumber: boolean }
 *   buildPlan(answers: SetupAnswers, current: CurrentState): SetupPlan   // see PlanItem in types-plan.ts
 *   inputDefault(input: InlineInput): InlineValue; MAX_MAIN_CARDS = 6
 *   normalizeSlug(text: string): string
 *   setupText(path: string): string                          // resolves keys like "setup.modules.fnb_tables.question"
 */

export type { SetupCard } from "./cards.js";
export { defaultModuleAnswers, inputDefault, MAX_MAIN_CARDS, pickCards, setModuleAnswer } from "./cards.js";
export { fitOf } from "./fit.js";
export { GENERIC_MODULES, MODULE_SETUPS } from "./modules/index.js";
export { buildPlan, emptyAnswers, normalizeSlug, suggestedAnswers, validateTax } from "./plan.js";
export { starterCategories } from "./starter.js";
export type { SubtypeInfo } from "./subtypes.js";
export { defaultSelling, orderedSubtypes, presetOf, SUBTYPES, sellingOptions } from "./subtypes.js";
export { setupText } from "./text.js";
export * from "./types.js";
export * from "./types-plan.js";
