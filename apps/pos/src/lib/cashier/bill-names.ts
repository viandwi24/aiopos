// The name a bill gets when the cashier just taps "Simpan tagihan": "Tagihan 3". One more than the highest
// "Tagihan N" already among the outlet's open bills, so a name is never offered twice while those bills are open
// (review-ux-flow P2-6). The cashier may type another name instead.
const PATTERN = /^Tagihan (\d{1,6})$/i;

export function nextBillName(labels: readonly string[], prefix = "Tagihan"): string {
  let top = 0;
  for (const l of labels) {
    const n = PATTERN.exec(l.trim());
    if (n) top = Math.max(top, Number(n[1]));
  }
  return `${prefix} ${top + 1}`;
}
