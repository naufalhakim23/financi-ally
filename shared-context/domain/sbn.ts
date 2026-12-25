// Coupon schedule for Indonesian government bonds (SBN). Retail series
// (ORI, SBR, ST) pay monthly, FR pays twice a year; the last coupon is paid
// on the maturity date together with the principal.

export type Coupon = { date: string; amountMinor: number };

/** y-m-d plus n months, the day clamped to the month's length (Jan 31 + 1 → Feb 28). */
function addMonths(iso: string, n: number): string {
  const [y, m, d] = iso.split("-").map(Number) as [number, number, number];
  const first = new Date(Date.UTC(y, m - 1 + n, 1));
  const last = new Date(Date.UTC(first.getUTCFullYear(), first.getUTCMonth() + 1, 0)).getUTCDate();
  first.setUTCDate(Math.min(d, last));
  return first.toISOString().slice(0, 10);
}

/**
 * The next `max` coupons strictly after `after` (YYYY-MM-DD), counted back
 * from maturity every 12/freq months. Amounts are gross (before the final
 * tax on coupons), in IDR minor units: face × rate% / freq, rounded.
 *
 * ponytail: equal coupons, no first-period stub or day count. Retail SBN
 * pays a fixed amount per period, so this is the real figure there; floating
 * series (SBR, ST) use the current rate as an estimate.
 */
export function couponSchedule(
  maturity: string,
  freq: number,
  ratePct: number,
  faceMinor: number,
  after: string,
  max = 12,
): Coupon[] {
  const step = 12 / freq;
  const amountMinor = Math.round((faceMinor * ratePct) / 100 / freq);
  const dates: string[] = [];
  for (let k = 0; ; k++) {
    const d = addMonths(maturity, -k * step);
    if (d <= after) break;
    dates.push(d);
  }
  return dates
    .reverse()
    .slice(0, max)
    .map((date) => ({ date, amountMinor }));
}
