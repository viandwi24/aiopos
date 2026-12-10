import type { ApiClient, Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import { type Fetched, guard, type Result } from "../api/result.js";
import type { ApiProblem } from "../catalog/errors.js";
import { filenameFromDisposition } from "../reports/filters.js";

export type CommissionGroup = Schemas["CommissionGroup"];
export type CommissionRule = Schemas["CommissionRule"];
export type CommissionGroupDetail = Schemas["CommissionGroupDetail"];
export type CommissionMember = Schemas["CommissionMember"];
export type CommissionReport = Schemas["CommissionReport"];
export type CommissionReportRow = Schemas["CommissionReportRow"];
export type CommissionEntry = Schemas["CommissionEntry"];
export type RuleInput = Schemas["CommissionRuleInput"];
export type CommissionTier = Schemas["CommissionTier"];
export type CommissionPayable = Schemas["CommissionPayable"];
export type CommissionPayableRow = Schemas["CommissionPayableRow"];
export type CommissionPayout = Schemas["CommissionPayout"];
export type PayoutInput = Schemas["CommissionPayoutInput"];
export type MemberInput = Schemas["CommissionMemberInput"];
export type ExportFormat = "xlsx" | "csv";

export interface ReportQuery {
  from: string;
  to: string;
  membershipId?: string;
  outletId?: string;
  detail?: boolean;
}

/** Calls of the module staff.commission (PAR-09). A create carries a client id (UUIDv7), so a retry never doubles it. */
export class CommissionApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  groups(includeArchived = false) {
    return guard(() =>
      this.client.GET("/commission/groups", {
        params: { header: this.#header(), query: includeArchived ? { include_archived: true } : {} },
      }),
    );
  }

  group(id: string) {
    return guard(() =>
      this.client.GET("/commission/groups/{group_id}", {
        params: { header: this.#header(), path: { group_id: id } },
      }),
    );
  }

  createGroup(body: { id: string; name: string; rate_bp: number }) {
    return guard(() => this.client.POST("/commission/groups", { params: { header: this.#header() }, body }));
  }

  updateGroup(id: string, body: { name: string; rate_bp: number; archived: boolean }) {
    return guard(() =>
      this.client.PUT("/commission/groups/{group_id}", {
        params: { header: this.#header(), path: { group_id: id } },
        body,
      }),
    );
  }

  putRule(groupId: string, body: RuleInput) {
    return guard(() =>
      this.client.PUT("/commission/groups/{group_id}/rules", {
        params: { header: this.#header(), path: { group_id: groupId } },
        body,
      }),
    );
  }

  deleteRule(groupId: string, ruleId: string) {
    return guard(() =>
      this.client.DELETE("/commission/groups/{group_id}/rules/{rule_id}", {
        params: { header: this.#header(), path: { group_id: groupId, rule_id: ruleId } },
      }),
    );
  }

  putTiers(groupId: string, tiers: CommissionTier[]) {
    return guard(() =>
      this.client.PUT("/commission/groups/{group_id}/tiers", {
        params: { header: this.#header(), path: { group_id: groupId } },
        body: { tiers },
      }),
    );
  }

  /** "Sudah dibayar atau belum" of one month (`YYYY-MM`). */
  payable(month: string) {
    return guard(() =>
      this.client.GET("/commission/payable", { params: { header: this.#header(), query: { month } } }),
    );
  }

  payouts(month: string, membershipId?: string) {
    return guard(() =>
      this.client.GET("/commission/payouts", {
        params: {
          header: this.#header(),
          query: { month, ...(membershipId ? { membership_id: membershipId } : {}) },
        },
      }),
    );
  }

  /** Append-only: a correction is another call with a negative amount and `reverses_id`. The id makes a retry safe. */
  recordPayout(body: PayoutInput) {
    return guard(() => this.client.POST("/commission/payouts", { params: { header: this.#header() }, body }));
  }

  members(groupId?: string) {
    return guard(() =>
      this.client.GET("/commission/members", {
        params: { header: this.#header(), query: groupId ? { group_id: groupId } : {} },
      }),
    );
  }

  createMember(body: MemberInput) {
    return guard(() => this.client.POST("/commission/members", { params: { header: this.#header() }, body }));
  }

  updateMember(id: string, body: MemberInput) {
    return guard(() =>
      this.client.PUT("/commission/members/{member_id}", {
        params: { header: this.#header(), path: { member_id: id } },
        body,
      }),
    );
  }

  deleteMember(id: string) {
    return guard(() =>
      this.client.DELETE("/commission/members/{member_id}", {
        params: { header: this.#header(), path: { member_id: id } },
      }),
    );
  }

  report(q: ReportQuery) {
    return guard(() =>
      this.client.GET("/commission/report", {
        params: { header: this.#header(), query: reportQuery(q) },
      }),
    );
  }

  /** The export is a file behind the session cookie: read as a blob, saved by the page. */
  export(q: ReportQuery, format: ExportFormat): Promise<Result<{ blob: Blob; filename: string | null }>> {
    return guard(async () => {
      const answer = (await this.client.GET("/commission/report/export", {
        params: { header: this.#header(), query: { ...reportQuery(q), format } },
        parseAs: "blob",
      })) as Fetched<Blob>;
      if (answer.data === undefined) return answer as Fetched<never>;
      const filename = filenameFromDisposition(answer.response.headers.get("Content-Disposition"));
      return { ...answer, data: { blob: answer.data, filename } };
    });
  }
}

function reportQuery(q: ReportQuery) {
  return {
    from: q.from,
    to: q.to,
    ...(q.membershipId ? { membership_id: q.membershipId } : {}),
    ...(q.outletId ? { outlet_id: q.outletId } : {}),
    ...(q.detail ? { detail: true } : {}),
  };
}

/** One Indonesian sentence for a refused call. */
export function commissionProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    { ...messages.commission.errors },
    {
      forbidden: messages.commission.errors.forbidden,
      notFound: messages.commission.errors.commission_not_found,
    },
  );
}
