# 0018: v2 UX pass (money style, trade cash, hidden balances, landing shader)

Date: 2026-12-25 · Status: accepted

## Context
A two-advisor council reviewed v2's UI/UX after V6 and asked about adding
three.js, p5.js, Shadertoy-style shaders or Spline.

## Decisions
- **Money format:** `Intl.NumberFormat` with `currencyDisplay: "code"` and the
  currency's own scale (IDR 0, USD 2). The viewer's locale places the code and
  separators. ISO codes, not symbols, because `$` means USD, SGD and AUD and
  the app shows several currencies side by side (the Wise/Stripe style).
- **Trades move cash (opt-out):** the trade form books the cash leg in the same
  account by default, like Ghostfolio's "update cash balance" and Sharesight.
  `trades.cash_tx_id` links it; deleting the trade deletes it. Same currency
  only; a USD stock from an IDR account still needs the user's own transfer.
- **Balances hidden by default**, `H` or the sidebar toggles it, Settings keeps
  the choice. Amounts, chart axes and quantities are masked; percentages stay.
- **Landing shader:** one raw WebGL2 fragment shader (~3 KB), lazy-loaded,
  paused off-screen and when the tab is hidden, DPR capped at 1.5, skipped
  under `prefers-reduced-motion` or without WebGL2. three.js (~150 KB), p5.js
  (~250 KB) and Spline (0.5–1 MB, third-party runtime) were rejected: none of
  them is worth its weight for one background on one page.
- **Red** stays for market losses (every broker does it) and errors; ordinary
  spending is never red.

## Consequences
- App screens are lazy routes; recharts, motion, react-use-measure and five
  unused shadcn components are gone.
- Old trades keep `cash_tx_id` null and show in Recent activity as trade rows.
