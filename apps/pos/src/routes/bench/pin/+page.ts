import { error } from "@sveltejs/kit";

// The PIN speed page exists only in a build with VITE_POS_BENCH=1 (issue #21). A release build has no such route:
// the page and its worker are not even in the build, so nothing of it is precached on the tablet.
export function load(): void {
  if (import.meta.env.VITE_POS_BENCH !== "1") error(404, "Not found");
}
