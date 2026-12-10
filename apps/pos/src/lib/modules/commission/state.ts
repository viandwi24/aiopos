// Who did which line, per cart line, in memory. The slot component fills it as the cashier picks; the sale hook reads
// it once and then forgets the lines of the paid cart. Pure apart from the module-level map.

const byLine = new Map<string, { id: string; name: string }>();

export function staffOf(lineId: string): { id: string; name: string } | undefined {
  return byLine.get(lineId);
}

export function setStaff(lineId: string, staff: { id: string; name: string } | null): void {
  if (staff === null) byLine.delete(lineId);
  else byLine.set(lineId, staff);
}

export function allStaff(): ReadonlyMap<string, { id: string; name: string }> {
  return byLine;
}

export function clearStaff(): void {
  byLine.clear();
}
