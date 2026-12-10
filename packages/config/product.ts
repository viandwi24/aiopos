/**
 * Product identity, the single place the name is written. UI text takes the name from here
 * (message files use a `{name}` placeholder); code, packages and API identifiers never carry it.
 */
export const product = {
  name: "LunarPOS",
  /** Install name under the app icon and in the PWA manifest. */
  shortName: "LunarPOS",
  themeColor: "#ce4508",
  backgroundColor: "#f5f4f0",
} as const;

/** Fill `{name}` in a message with the product name. */
export function withProduct(message: string): string {
  return message.replaceAll("{name}", product.name);
}
