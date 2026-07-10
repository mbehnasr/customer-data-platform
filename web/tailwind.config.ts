import type { Config } from "tailwindcss";

// Semantic tokens backed by CSS variables (see src/app/globals.css) so light and
// dark themes swap via data-theme on <html>. See web/DESIGN.md.
const v = (name: string) => `rgb(var(--${name}) / <alpha-value>)`;

export default {
  content: ["./src/**/*.{ts,tsx}"],
  theme: {
    extend: {
      colors: {
        canvas: v("canvas"),
        surface: { DEFAULT: v("surface"), 2: v("surface-2"), 3: v("surface-3") },
        inverse: { DEFAULT: v("inverse"), ink: v("inverse-ink") },
        ink: { DEFAULT: v("ink"), 2: v("ink-2"), 3: v("ink-3"), 4: v("ink-4") },
        line: { DEFAULT: v("line"), 2: v("line-2"), 3: v("line-3") },
        brand: { DEFAULT: v("brand"), hover: v("brand-hover"), tint: v("brand-tint") },
        ok: { bg: v("ok-bg"), fg: v("ok-fg"), line: v("ok-line") },
        warn: { bg: v("warn-bg"), fg: v("warn-fg"), line: v("warn-line") },
        danger: { bg: v("danger-bg"), fg: v("danger-fg"), line: v("danger-line") },
      },
      fontFamily: {
        sans: ["var(--font-sans)", "system-ui", "sans-serif"],
        mono: ["var(--font-mono)", "ui-monospace", "monospace"],
      },
    },
  },
  plugins: [],
} satisfies Config;
