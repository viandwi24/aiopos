import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { type Fetched, guard, type Result } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";
import { fill } from "../catalog/text.js";
import { filenameFromDisposition } from "../reports/filters.js";

export type AttendanceSettings = Schemas["AttendanceSettings"];
export type AttendanceWeek = Schemas["AttendanceWeek"];
export type AttendanceShift = Schemas["AttendanceShift"];
export type AttendanceStaff = Schemas["AttendanceStaff"];
export type AttendanceDay = Schemas["AttendanceDay"];
export type AttendanceDayRow = Schemas["AttendanceDayRow"];
export type AttendanceEvent = Schemas["AttendanceEvent"];
export type AttendanceRecap = Schemas["AttendanceRecap"];
export type AttendanceRecapRow = Schemas["AttendanceRecapRow"];
export type AttendanceOutletLocation = Schemas["AttendanceOutletLocation"];
export type AttendanceBulkSchedule = Schemas["AttendanceBulkSchedule"];
export type CorrectionCreate = Schemas["AttendanceCorrectionCreate"];
export type ExportFormat = "xlsx" | "csv";

/** Calls of the module staff.attendance (MOD-08). A correction id is made by the caller and doubles as the Idempotency-Key. */
export class AttendanceApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  settings() {
    return guard(() => this.client.GET("/staff-attendance/settings", { params: { header: this.#header() } }));
  }

  updateSettings(body: Partial<AttendanceSettings>) {
    return guard(() =>
      this.client.PATCH("/staff-attendance/settings", { params: { header: this.#header() }, body }),
    );
  }

  week(weekStart: string) {
    return guard(() =>
      this.client.GET("/staff-attendance/schedule", {
        params: { header: this.#header(), query: { week_start: weekStart } },
      }),
    );
  }

  saveWeek(weekStart: string, entries: AttendanceShift[]) {
    return guard(() =>
      this.client.PUT("/staff-attendance/schedule", {
        params: { header: this.#header() },
        body: { week_start: weekStart, entries },
      }),
    );
  }

  copyWeek(from: string, to: string, overwrite: boolean) {
    return guard(() =>
      this.client.POST("/staff-attendance/schedule/copy", {
        params: { header: this.#header() },
        body: { from_week_start: from, to_week_start: to, overwrite },
      }),
    );
  }

  bulkSchedule(body: AttendanceBulkSchedule) {
    return guard(() =>
      this.client.POST("/staff-attendance/schedules/bulk", { params: { header: this.#header() }, body }),
    );
  }

  locations() {
    return guard(() =>
      this.client.GET("/staff-attendance/locations", { params: { header: this.#header() } }),
    );
  }

  setLocation(outletId: string, latitude: number | null, longitude: number | null) {
    return guard(() =>
      this.client.PUT("/staff-attendance/locations/{outlet_id}", {
        params: { header: this.#header(), path: { outlet_id: outletId } },
        body: { latitude, longitude },
      }),
    );
  }

  day(date: string) {
    return guard(() =>
      this.client.GET("/staff-attendance/days", { params: { header: this.#header(), query: { date } } }),
    );
  }

  correct(body: CorrectionCreate) {
    return guard(() =>
      this.client.POST("/staff-attendance/corrections", {
        params: { header: { ...this.#header(), "Idempotency-Key": body.id } },
        body,
      }),
    );
  }

  recap(from: string, to: string) {
    return guard(() =>
      this.client.GET("/staff-attendance/recap", { params: { header: this.#header(), query: { from, to } } }),
    );
  }

  /** The export is a file behind the session cookie: read as a blob, saved by the page. */
  export(
    from: string,
    to: string,
    format: ExportFormat,
  ): Promise<Result<{ blob: Blob; filename: string | null }>> {
    return guard(async () => {
      const answer = (await this.client.GET("/staff-attendance/recap/export", {
        params: { header: this.#header(), query: { from, to, format } },
        parseAs: "blob",
      })) as Fetched<Blob>;
      if (answer.data === undefined) return answer as Fetched<never>;
      const filename = filenameFromDisposition(answer.response.headers.get("Content-Disposition"));
      return { ...answer, data: { blob: answer.data, filename } };
    });
  }
}

/** One Indonesian sentence for a refused call. */
export function attendanceProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    { ...messages.attendance.errors },
    { forbidden: messages.attendance.errors.forbidden },
  );
}

/** "7 j 52 mnt" for minutes of work. */
export function hoursText(min: number): string {
  const total = Math.max(0, Math.trunc(min));
  return fill(messages.attendance.hours, {
    h: Math.floor(total / 60),
    m: String(total % 60).padStart(2, "0"),
  });
}

/** The Monday on or before a `YYYY-MM-DD` day. */
export function mondayOf(day: string): string {
  const at = new Date(`${day}T12:00:00Z`);
  const back = (at.getUTCDay() + 6) % 7;
  at.setUTCDate(at.getUTCDate() - back);
  return at.toISOString().slice(0, 10);
}

/** A day moved by `days` (negative for before). */
export function shiftDay(day: string, days: number): string {
  const at = new Date(`${day}T12:00:00Z`);
  at.setUTCDate(at.getUTCDate() + days);
  return at.toISOString().slice(0, 10);
}

/** The seven days of a week that starts on `monday`. */
export function weekDays(monday: string): string[] {
  return Array.from({ length: 7 }, (_, i) => shiftDay(monday, i));
}

const WEEKDAYS = ["Min", "Sen", "Sel", "Rab", "Kam", "Jum", "Sab"];
/** "Sen 7" for a day. */
export function weekdayShort(day: string): string {
  const at = new Date(`${day}T12:00:00Z`);
  return `${WEEKDAYS[at.getUTCDay()]} ${at.getUTCDate()}`;
}

/** First and last day of the month `back` months before the month of `day`. */
export function monthRange(day: string, back = 0): { from: string; to: string } {
  const at = new Date(`${day}T12:00:00Z`);
  const first = new Date(Date.UTC(at.getUTCFullYear(), at.getUTCMonth() - back, 1, 12));
  const last = new Date(Date.UTC(first.getUTCFullYear(), first.getUTCMonth() + 1, 0, 12));
  return { from: first.toISOString().slice(0, 10), to: last.toISOString().slice(0, 10) };
}

/** The instant of a local wall time (`YYYY-MM-DD` and `HH:MM`) in `timeZone`, as an ISO string (no zone library). */
export function localToIso(day: string, hhmm: string, timeZone: string): string {
  const guess = Date.parse(`${day}T${hhmm}:00Z`);
  const offsetAt = (at: number) => {
    const p = new Intl.DateTimeFormat("en-CA", {
      timeZone,
      hourCycle: "h23",
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
    }).formatToParts(new Date(at));
    const v = (t: string) => Number(p.find((x) => x.type === t)?.value);
    return Date.UTC(v("year"), v("month") - 1, v("day"), v("hour"), v("minute"), v("second")) - at;
  };
  // Two passes settle the offset across a zone change.
  const first = guess - offsetAt(guess);
  return new Date(guess - offsetAt(first)).toISOString();
}

/** "08:03" (24 hours) of an instant in `timeZone`, for a time input. */
export function timeInput(iso: string, timeZone: string): string {
  const p = new Intl.DateTimeFormat("en-GB", {
    timeZone,
    hourCycle: "h23",
    hour: "2-digit",
    minute: "2-digit",
  }).format(new Date(iso));
  return p;
}

/** `YYYY-MM-DD` of an instant in `timeZone`. */
export function dayOfInstant(iso: string, timeZone: string): string {
  return new Intl.DateTimeFormat("en-CA", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).format(new Date(iso));
}
