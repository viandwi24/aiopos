export async function readStdinJson<T>(): Promise<T> {
  const text = await Bun.stdin.text();
  return (text.trim() ? JSON.parse(text) : {}) as T;
}
