import { clsx, type ClassValue } from "clsx";
import { extendTailwindMerge } from "tailwind-merge";

// The custom type roles in index.css (text-body, text-label, ...) look like
// colors to tailwind-merge, so `cn("text-body", "text-dim")` silently dropped
// the size. Registering them as font sizes keeps both.
const twMerge = extendTailwindMerge({
  extend: {
    classGroups: {
      "font-size": [
        {
          text: [
            "display-xl", "display", "title", "headline", "body-lg", "body", "label", "caption",
            "overline", "amount-hero", "amount-lg", "amount", "amount-sm", "mono-meta",
          ],
        },
      ],
    },
  },
});

/** Tailwind-aware class join: later classes win over earlier conflicting ones. */
export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}
