// Labels of the visitor report's buckets (PAR-08). The server's key is `00`..`23` (hour), `1`..`7` (weekday, 1 =
// Monday), `YYYY-MM-DD` (day) or `YYYY-MM` (month) in the business zone.
import { messages } from "#lib";
import type { VisitorGroup } from "./api.js";
import { day as dayText } from "./format.js";

const v = messages.reports.visitorReport;

export function bucketLabel(group: VisitorGroup, key: string): string {
  switch (group) {
    case "hour":
      return `${key}.00–${key}.59`;
    case "weekday":
      return v.weekdays[Number(key)] ?? key;
    case "day":
      return dayText(key);
    default:
      return key;
  }
}
