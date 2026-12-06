export function toNumber(value: string | null | undefined): number {
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : 0;
}

export function percentOf(used: number, limit: number): number | undefined {
  return limit > 0 ? Math.round((used / limit) * 100) : undefined;
}
