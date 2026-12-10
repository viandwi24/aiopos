import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const insightsDailyTallySetup: ModuleSetup = {
  key: "insights.daily_tally",
  group: "other",
  questionKey: "setup.modules.insights_daily_tally.question",
  descriptionKey: "setup.modules.insights_daily_tally.description",
  illustration: "module-insights-daily-tally",
  weight: 900,
  fit: fitMapOf("insights.daily_tally"),
  dependsOn: [],
  effects: [{ kind: "enable_module" }],
};
