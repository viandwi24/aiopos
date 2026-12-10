import { flushSync, mount, unmount } from "svelte";

/** Mount a component into document.body; returns the container and a cleanup. */
export function render<P extends Record<string, unknown>>(component: unknown, props: P) {
  const target = document.createElement("div");
  document.body.appendChild(target);
  // biome-ignore lint/suspicious/noExplicitAny: test helper, the component type comes from a .svelte import
  const instance = mount(component as any, { target, props });
  flushSync();
  return {
    target,
    cleanup: () => {
      unmount(instance);
      target.remove();
    },
  };
}

export { flushSync };
