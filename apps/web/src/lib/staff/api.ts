import type { ApiClient, Schemas } from "@pos/contracts";
import { guard, type Result } from "../api/result.js";

export type Outlet = Schemas["Outlet"];
export type CreateStaff = Schemas["CreateStaffRequest"];
export type UpdateStaff = Schemas["UpdateStaffRequest"];
export type Role = NonNullable<Schemas["Staff"]["role"]>;

/** A person of the staff list with the fields the screen needs always present (the contract marks none required). */
export interface Person {
  id: string;
  display_name: string;
  role: Role;
  status: "active" | "disabled";
  has_pin: boolean;
  all_outlets: boolean;
  outlet_ids: string[];
  /** Manual discount limit in basis points (2000 = 20%); null when the server did not say. */
  discount_limit_bp: number | null;
}

/** Reads one staff entry of an answer; an entry without an id, name, role or status is not shown. */
export function toPerson(raw: Schemas["Staff"]): Person | null {
  if (!raw.id || raw.display_name === undefined || !raw.role || !raw.status) return null;
  return {
    id: raw.id,
    display_name: raw.display_name,
    role: raw.role,
    status: raw.status,
    has_pin: raw.has_pin === true,
    all_outlets: raw.all_outlets === true,
    outlet_ids: raw.outlet_ids ?? [],
    discount_limit_bp: typeof raw.discount_limit_bp === "number" ? raw.discount_limit_bp : null,
  };
}

function one(result: Result<Schemas["Staff"]>): Result<Person> {
  if (!result.ok) return result;
  const person = toPerson(result.data);
  if (person) return { ok: true, data: person, etag: result.etag };
  return { ok: false, problem: { status: 502, code: "malformed_reply" } };
}

/** Staff calls of the admin web (CORE-05). A PIN only goes out in a body; no answer ever carries it. */
export class StaffApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  outlets() {
    return guard(() => this.client.GET("/outlets", { params: { header: this.#header() } }));
  }

  async list(): Promise<Result<{ items: Person[] }>> {
    const result = await guard(() => this.client.GET("/staff", { params: { header: this.#header() } }));
    if (!result.ok) return result;
    const items = (result.data.items ?? []).flatMap((raw) => toPerson(raw) ?? []);
    return { ok: true, data: { items }, etag: result.etag };
  }

  /** The id is made in the browser and is the `Idempotency-Key`, so a retry never adds a second person. */
  async create(body: CreateStaff): Promise<Result<Person>> {
    return one(
      await guard(() =>
        this.client.POST("/staff", {
          params: { header: { ...this.#header(), "Idempotency-Key": body.id } },
          body,
        }),
      ),
    );
  }

  /** Only the fields in `body` change. A `pin` sets a new PIN; `status: "disabled"` also removes it. */
  async update(id: string, body: UpdateStaff): Promise<Result<Person>> {
    return one(
      await guard(() =>
        this.client.PATCH("/staff/{staff_id}", {
          params: { header: this.#header(), path: { staff_id: id } },
          body,
        }),
      ),
    );
  }
}
