import type { Config } from "tailwindcss";

// Design tokens — see web/DESIGN.md. Terracotta accent on warm stone; a
// distinctive humanist grotesque for UI, mono for ids/keys/code.
export default {
  content: ["./src/**/*.{ts,tsx}"],
  theme: {
    extend: {
      colors: {
        brand: { DEFAULT: "#c96442", hover: "#b5563a", tint: "#f3e6df" },
        canvas: "#faf9f5",
      },
      fontFamily: {
        sans: ["var(--font-sans)", "system-ui", "sans-serif"],
        mono: ["var(--font-mono)", "ui-monospace", "monospace"],
      },
    },
  },
  plugins: [],
} satisfies Config;
