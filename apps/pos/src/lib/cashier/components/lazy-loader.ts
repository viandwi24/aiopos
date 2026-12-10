// The download logic of lazy.svelte, free of Svelte so it can be tested: one download at a time (a double tap while
// loading does nothing), a failed one resets so the next start tries again, and a failure while somebody is waiting
// for the screen (`wanted`) is reported.

export interface LazyLoader {
  /** Starts the download unless one is running or it already finished. Returns false when nothing was started. */
  start(wanted: boolean): boolean;
}

export function createLazyLoader<T>(
  load: () => Promise<T>,
  onLoaded: (value: T) => void,
  onFailed: (wanted: boolean) => void,
): LazyLoader {
  let state: "idle" | "loading" | "done" = "idle";
  return {
    start(wanted) {
      if (state !== "idle") return false;
      state = "loading";
      load().then(
        (value) => {
          state = "done";
          onLoaded(value);
        },
        () => {
          state = "idle";
          onFailed(wanted);
        },
      );
      return true;
    },
  };
}
