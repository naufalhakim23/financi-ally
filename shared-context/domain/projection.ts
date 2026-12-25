// Scenario cone for the portfolio: where today's value plus a monthly top-up
// lands if the future looks like the mix's own past. Not a forecast.
//
// Log returns are taken as normal with the given annual drift and volatility,
// so a lump sum after t years is lognormal. low and high are its 10th and
// 90th percentiles. With top-ups each contribution gets the same percentile
// and they are summed (treating them as perfectly correlated), which is a
// close and slightly wide approximation of the true band.

export interface ConePoint {
  month: number;
  low: number;
  mid: number;
  high: number;
  /** today's value plus top-ups so far */
  invested: number;
}

const Z90 = 1.2815515655446004;

/** Months from 0 to years×12. Contributions land at the end of each month. */
export function projectCone(value: number, monthly: number, years: number, drift: number, volatility: number): ConePoint[] {
  const at = (z: number, t: number) => Math.exp(drift * t + z * volatility * Math.sqrt(t));
  const out: ConePoint[] = [];
  for (let m = 0; m <= years * 12; m++) {
    const p = { month: m, low: 0, mid: 0, high: 0, invested: value + monthly * m };
    for (const [amount, t] of [[value, m / 12] as const, ...Array.from({ length: m }, (_, k) => [monthly, (m - k - 1) / 12] as const)]) {
      p.low += amount * at(-Z90, t);
      p.mid += amount * at(0, t);
      p.high += amount * at(Z90, t);
    }
    out.push(p);
  }
  return out;
}
