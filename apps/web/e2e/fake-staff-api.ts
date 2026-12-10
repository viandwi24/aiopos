// The staff part of the API (docs/architecture/openapi.yaml, tag staff) on top of the catalog fake: the list, add,
// and change with the rules the screen relies on (PIN length by role, a PIN unique per business, the last owner stays,
// nobody disables themselves, a new PIN when the role needs a longer one, 403 `reauth_required`). A PIN is kept only to
// check it is unique; no answer carries it.
import type { Route } from "@playwright/test";
import { ACCOUNT, FakeCatalogApi, type Seen } from "./fake-catalog-api";

export const STAFF_OUTLET = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
export const STAFF_OUTLET_2 = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
/** The signed-in owner is also a staff entry: disabling oneself must be refused. */
export const SELF = "cccccccc-cccc-4ccc-8ccc-cccccccccccc";

type Role = "owner" | "manager" | "supervisor" | "cashier";
interface Person {
  id: string;
  display_name: string;
  role: Role;
  has_login: boolean;
  has_pin: boolean;
  status: "active" | "disabled";
  all_outlets: boolean;
  outlet_ids: string[];
  permissions_add: string[];
  permissions_remove: string[];
  discount_limit_bp: number;
}

const LIMIT: Record<Role, number> = { owner: 10000, manager: 5000, supervisor: 2000, cashier: 0 };

function lengthOk(role: Role, n: number): boolean {
  return role === "cashier" ? n >= 4 && n <= 6 : n === 6;
}

export class FakeStaffApi extends FakeCatalogApi {
  people: Person[] = [];
  /** Milliseconds the staff list takes to answer (the device list has its own delay in the base fake). */
  staffDelayMs = 0;
  /** The sensitive calls answer 403 `reauth_required` until the password is entered again. */
  needReauth = false;
  private pins = new Map<string, string>();
  constructor() {
    super();
    this.outlets = [
      { id: STAFF_OUTLET, name: "Kemang", code: "KMG" },
      { id: STAFF_OUTLET_2, name: "Senopati", code: "SNP" },
    ];
    this.addPerson("Rani", "owner", null, { id: SELF });
  }

  addPerson(name: string, role: Role, pin: string | null = "1234", extra: Partial<Person> = {}): Person {
    const person: Person = {
      id: crypto.randomUUID(),
      display_name: name,
      role,
      has_login: role === "owner",
      has_pin: pin !== null,
      status: "active",
      all_outlets: true,
      outlet_ids: [],
      permissions_add: [],
      permissions_remove: [],
      discount_limit_bp: LIMIT[role],
      ...extra,
    };
    this.people.push(person);
    if (pin !== null) this.pins.set(person.id, pin);
    return person;
  }

  /** What the tablets would be sent, for checking that a PIN reached the server and is not in any answer. */
  pinOf(id: string): string | undefined {
    return this.pins.get(id);
  }

  override async handle(route: Route): Promise<void> {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname.replace(/^\/v1/, "");
    const mine =
      request.method() !== "OPTIONS" &&
      (path === "/staff" || path.startsWith("/staff/") || path === "/auth/reauth");
    if (!mine) return super.handle(route);

    const body = request.postData() ? JSON.parse(request.postData() as string) : undefined;
    const seen: Seen = { method: request.method(), path, body, headers: request.headers() };
    this.seen.push(seen);
    if (!this.signedIn) return this.problem(route, 401, "unauthenticated");
    if (request.method() !== "GET" && !seen.headers["x-csrf-token"])
      return this.problem(route, 403, "csrf_required");

    if (path === "/auth/reauth") {
      if (body?.password !== ACCOUNT.password) return this.problem(route, 401, "invalid_credentials");
      this.needReauth = false;
      return route.fulfill({
        status: 204,
        headers: {
          "access-control-allow-origin": request.headers().origin ?? "*",
          "access-control-allow-credentials": "true",
        },
      });
    }
    if (path === "/staff" && request.method() === "GET") {
      if (this.staffDelayMs > 0) await new Promise((r) => setTimeout(r, this.staffDelayMs));
      return this.reply(route, 200, { items: this.people.map((p) => ({ ...p })) });
    }
    if (this.failNext) {
      const { status, code } = this.failNext;
      this.failNext = null;
      return this.problem(route, status, code);
    }
    if (this.needReauth) return this.problem(route, 403, "reauth_required");
    if (path === "/staff" && request.method() === "POST") return this.createOnce(route, seen, body);
    return this.change(route, path.split("/")[2] ?? "", body);
  }

  private pinTaken(pin: string, self: string): boolean {
    return [...this.pins].some(([id, other]) => id !== self && other === pin);
  }

  private createOnce(route: Route, seen: Seen, body: Record<string, unknown>): Promise<void> {
    return this.once(route, seen.headers, body, () => this.create(route, body));
  }

  private async create(route: Route, body: Record<string, unknown>): Promise<void> {
    const role = body.role as Role;
    const pin = String(body.pin ?? "");
    if (this.people.some((p) => p.id === body.id)) return this.problem(route, 409, "id_taken");
    if (!/^[0-9]+$/.test(pin) || !lengthOk(role, pin.length)) return this.problem(route, 422, "pin_length");
    if (this.pinTaken(pin, "")) return this.problem(route, 409, "pin_taken");
    const person = this.addPerson(String(body.display_name).trim(), role, pin, {
      id: String(body.id),
      all_outlets: body.all_outlets !== false,
      outlet_ids: (body.outlet_ids as string[] | undefined) ?? [],
    });
    return this.reply(route, 201, { ...person });
  }

  private async change(route: Route, id: string, body: Record<string, unknown>): Promise<void> {
    const person = this.people.find((p) => p.id === id);
    if (!person) return this.problem(route, 404, "not_found");
    const role = (body.role as Role | undefined) ?? person.role;
    const status = (body.status as Person["status"] | undefined) ?? person.status;
    const owners = this.people.filter((p) => p.role === "owner" && p.status === "active").length;
    if (
      person.role === "owner" &&
      person.status === "active" &&
      (role !== "owner" || status !== "active") &&
      owners <= 1
    )
      return this.problem(route, 422, "last_owner");
    if (status === "disabled" && person.status === "active" && person.id === SELF)
      return this.problem(route, 422, "cannot_disable_self");

    let hasPin = person.has_pin;
    let pin: string | undefined;
    if (status === "disabled") {
      if (body.pin !== undefined)
        return this.problem(route, 422, "validation", "Staf nonaktif tidak punya PIN.");
      hasPin = false;
    } else if (body.pin !== undefined) {
      pin = String(body.pin);
      if (!/^[0-9]+$/.test(pin) || !lengthOk(role, pin.length)) return this.problem(route, 422, "pin_length");
      if (this.pinTaken(pin, id)) return this.problem(route, 409, "pin_taken");
      hasPin = true;
    } else if (!hasPin && role !== "owner") {
      return this.problem(route, 422, "pin_required");
    } else if (hasPin && !lengthOk(role, (this.pins.get(id) ?? "").length)) {
      return this.problem(route, 422, "pin_required");
    }
    if (typeof body.display_name === "string") {
      const name = body.display_name.trim();
      if (name === "") return this.problem(route, 422, "validation", "Nama wajib diisi.");
      person.display_name = name;
    }
    if (role !== person.role) person.discount_limit_bp = LIMIT[role];
    person.role = role;
    person.status = status;
    person.has_pin = hasPin;
    if (status === "disabled") this.pins.delete(id);
    else if (pin !== undefined) this.pins.set(id, pin);
    if (body.all_outlets !== undefined) person.all_outlets = Boolean(body.all_outlets);
    if (body.outlet_ids !== undefined) person.outlet_ids = body.outlet_ids as string[];
    if (person.all_outlets) person.outlet_ids = [];
    return this.reply(route, 200, { ...person });
  }
}
