// The money math both clients run. Ported from mobile/src/lib/checks.ts when
// these modules moved here, plus coverage for money.ts itself, the conversion
// that every amount on every screen passes through and that had no test.
//
// Deliberately narrow: it covers arithmetic that would otherwise be wrong
// silently. Rendering is verified by looking at the apps.

import { describe, expect, it } from "vitest";

import { convert, rateCaption, rateFor, type RateTable } from "./fx";
import { format, scale, toMinor } from "./money";
import { couponSchedule } from "./sbn";

// ── fixtures ────────────────────────────────────────────────────────────────

const rates: RateTable = {
  rates: [
    { base: "USD", quote: "IDR", rate: "16284" },
    { base: "USD", quote: "SGD", rate: "1.35" },
  ],
  asOf: "2026-07-31T00:00:00Z",
};

describe("money", () => {
  it("knows each currency's scale", () => {
    expect(scale("IDR")).toBe(0);
    expect(scale("USD")).toBe(2);
    expect(scale("KWD")).toBe(3);
  });

  it("parses decimal input at the currency's scale", () => {
    expect(toMinor("USD", "50.00")).toBe(5000);
    expect(toMinor("USD", "50")).toBe(5000);
    expect(toMinor("USD", "50.5")).toBe(5050);
    expect(toMinor("IDR", "50000")).toBe(50_000);
    expect(toMinor("KWD", "1.234")).toBe(1234);
    expect(toMinor("USD", ".5")).toBe(50);
  });

  it("rejects what would silently lose money", () => {
    expect(() => toMinor("USD", "50.005")).toThrow(); // more precision than the currency has
    expect(() => toMinor("IDR", "50.5")).toThrow(); // IDR has no minor unit at all
    expect(() => toMinor("USD", "-5")).toThrow();
    expect(() => toMinor("USD", "1.2.3")).toThrow();
    expect(() => toMinor("USD", "abc")).toThrow();
    expect(() => toMinor("USD", "")).toThrow();
  });

  it("round-trips through format", () => {
    expect(format("USD", 5050)).toBe("50.50");
    expect(format("USD", 5)).toBe("0.05");
    expect(format("IDR", 50_000)).toBe("50000");
    expect(format("USD", -5050)).toBe("-50.50");
    expect(toMinor("USD", format("USD", 123_456))).toBe(123_456);
  });
});

// ── fx ──────────────────────────────────────────────────────────────────────

describe("fx", () => {
  it("resolves direct, identity, inverted and missing paths", () => {
    expect(rateFor("USD", "IDR", rates)).toBe(16284);
    expect(rateFor("IDR", "IDR", rates)).toBe(1);
    expect(rateFor("IDR", "USD", rates)).toBeCloseTo(1 / 16284, 12);
    expect(rateFor("EUR", "IDR", rates)).toBeNull();
  });

  it("converts across differing scales", () => {
    // USD has two decimals, IDR none: $100.00 → Rp 1,628,400.
    expect(convert(10_000, "USD", "IDR", rates)).toBe(1_628_400);
    expect(convert(1_628_400, "IDR", "USD", rates)).toBe(10_000);
  });

  it("returns null rather than a wrong number when no rate exists", () => {
    expect(convert(1, "EUR", "IDR", rates)).toBeNull();
    expect(rateCaption("EUR", "IDR", rates)).toBeNull();
  });

  it("captions the rate it used", () => {
    expect(rateCaption("USD", "IDR", rates)).toMatch(/^1 USD = 16,284 IDR/);
  });
});

// ── ledger ──────────────────────────────────────────────────────────────────


// ── sbn ─────────────────────────────────────────────────────────────────────

describe("couponSchedule", () => {
  it("pays monthly up to and including maturity", () => {
    // ORI: 6.25% on 12,000,000 → 62,500 a month.
    const c = couponSchedule("2027-02-15", 12, 6.25, 12_000_000, "2026-12-25");
    expect(c).toEqual([
      { date: "2027-01-15", amountMinor: 62_500 },
      { date: "2027-02-15", amountMinor: 62_500 },
    ]);
  });

  it("steps semiannually and clamps month ends", () => {
    const c = couponSchedule("2030-08-31", 2, 7, 1_000_000, "2029-01-01");
    expect(c.map((x) => x.date)).toEqual(["2029-02-28", "2029-08-31", "2030-02-28", "2030-08-31"]);
    expect(c[0]!.amountMinor).toBe(35_000);
  });

  it("is empty once matured and honours max", () => {
    expect(couponSchedule("2026-01-15", 12, 6, 1_000_000, "2026-01-15")).toEqual([]);
    expect(couponSchedule("2030-01-15", 12, 6, 1_000_000, "2026-01-01", 3)).toHaveLength(3);
  });
});
