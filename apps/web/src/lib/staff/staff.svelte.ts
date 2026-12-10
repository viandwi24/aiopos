import type { Result } from "../api/result.js";
import type { CreateStaff, Outlet, Person, StaffApi, UpdateStaff } from "./api.js";
import { staffProblemText } from "./errors.js";
import { sortPeople } from "./rules.js";

/**
 * What the staff screen shows: the people of the business and the outlets they can work at.
 * `askPassword` is the prompt for 403 `reauth_required`: true when the password was accepted.
 */
export class StaffStore {
  people = $state<Person[]>([]);
  outlets = $state<Outlet[]>([]);
  loaded = $state(false);
  loading = $state(false);
  error = $state<string | null>(null);
  /** The outlets are a second read; the form waits for it and says so when it failed. */
  outletsError = $state<string | null>(null);

  // Counts the list reads; a slow earlier answer must not cover a newer one (the same rule as #106).
  #latest = 0;

  constructor(
    private readonly api: StaffApi,
    private readonly askPassword: () => Promise<boolean>,
  ) {}

  outletNames(person: Person): string[] {
    return person.outlet_ids.flatMap((id) => this.outlets.find((o) => o.id === id)?.name ?? []);
  }

  async load(): Promise<void> {
    this.loading = true;
    this.error = null;
    const [, outlets] = await Promise.all([this.#fetch(), this.api.outlets()]);
    if (outlets.ok) {
      this.outlets = outlets.data.items;
      this.outletsError = null;
    } else {
      this.outletsError = staffProblemText(outlets.problem);
    }
    this.loading = false;
  }

  async refresh(): Promise<void> {
    await this.#fetch();
  }

  async #fetch(): Promise<void> {
    const mine = ++this.#latest;
    const result = await this.api.list();
    if (mine !== this.#latest) return;
    if (!result.ok) {
      this.error = staffProblemText(result.problem);
      return;
    }
    this.error = null;
    this.people = sortPeople(result.data.items);
    this.loaded = true;
  }

  create(body: CreateStaff): Promise<Result<Person>> {
    return this.#sensitive(() => this.api.create(body));
  }

  update(id: string, body: UpdateStaff): Promise<Result<Person>> {
    return this.#sensitive(() => this.api.update(id, body));
  }

  /** Changing staff asks for the password when it is over 15 minutes old; the same call then runs once more. */
  async #sensitive(run: () => Promise<Result<Person>>): Promise<Result<Person>> {
    const first = await run();
    if (first.ok || first.problem.code !== "reauth_required") return first;
    if (!(await this.askPassword())) return first;
    return run();
  }
}
