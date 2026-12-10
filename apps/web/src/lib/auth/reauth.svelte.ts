import type { AuthApi } from "./api.js";
import { reauthProblemText } from "./api.js";

/**
 * The password prompt for sensitive actions. A screen that gets 403 `reauth_required` calls `ask()`;
 * the dialog shows, and the answer is true once the password was accepted, false when the person gave up.
 */
export class Reauth {
  open = $state(false);
  busy = $state(false);
  error = $state<string | null>(null);

  #pending: Promise<boolean> | null = null;
  #settle: ((ok: boolean) => void) | null = null;

  constructor(private readonly api: AuthApi) {}

  /** Two actions that both need the password share one prompt. */
  ask(): Promise<boolean> {
    if (this.#pending) return this.#pending;
    this.error = null;
    this.open = true;
    this.#pending = new Promise<boolean>((resolve) => {
      this.#settle = resolve;
    });
    return this.#pending;
  }

  async submit(password: string): Promise<void> {
    if (this.busy || !this.#pending) return;
    this.busy = true;
    this.error = null;
    const result = await this.api.reauth(password);
    this.busy = false;
    if (!result.ok) {
      this.error = reauthProblemText(result.problem);
      return;
    }
    this.#finish(true);
  }

  cancel(): void {
    if (this.#pending) this.#finish(false);
  }

  #finish(ok: boolean): void {
    const settle = this.#settle;
    this.#pending = null;
    this.#settle = null;
    this.open = false;
    this.error = null;
    settle?.(ok);
  }
}
