# CDP Console — Design System

The authoritative design spec for the ops console (`web/`) and a reference for the
marketing site. Distilled from Anthropic's *prompting for frontend aesthetics*
guidance, calibrated for a **dense, functional ops tool** rather than a landing page.

## Principle: be opinionated, calibrated to the medium

The cookbook's core lesson is *be opinionated, avoid the generic "AI" look*. For a
console that means **committing to an identity and to density** — not dramatic
landing-page reveals. We already avoid the biggest anti-pattern (purple-on-white);
our job is craft.

| Cookbook principle | How it lands in an ops console |
|---|---|
| Distinctive typography, not system fonts | A real typeface (not `system-ui`/Inter/Arial). Deliberate scale, `tabular-nums` for data. |
| Dominant color + sharp accents | Terracotta is the single accent; everything else is warm-stone ink. No second brand hue. |
| Purposeful motion | 150–200ms ease on hover/expand only. Skeletons, not spinners-everywhere. Never animate on data refresh. |
| Atmosphere/depth | Subtle: one soft radial on empty states, real shadows on cards, not flat borders alone. Density stays high. |
| Designed states | Every view has intentional empty / loading (skeleton) / error (inline) states. |

## Tokens

**Color** (terracotta on warm stone):

| Token | Value | Use |
|---|---|---|
| brand | `#c96442` | primary actions, active tab, accents |
| brand-hover | `#b5563a` | hover on brand |
| brand-tint | `#f3e6df` | active tab bg, chips, selection |
| canvas | `#faf9f5` | page background |
| surface | `#ffffff` | cards, inputs |
| ink scale | Tailwind `stone-900…400` | text, from primary to muted |
| line | `stone-200` (`stone-100` subtle) | borders |
| status | green (sent/active), amber (identify/warn), red (error/destructive) | reserved — never a "series 4" color |

Status colors are reserved and always ship with a label, never color alone.

**Typography**: `var(--font-sans)` (Geist Sans via `next/font`) for UI;
`var(--font-mono)` (Geist Mono) for ids, keys, code chips. Scale: 12 / 14 / 16 / 20 / 28.
One weight jump between levels; `tracking-tight` on headings; `tabular-nums` on all
numbers and timestamps.

**Spacing rhythm**: card padding `p-5`; row gaps `gap-2`–`gap-2.5`; card stacks
`space-y-6`. Density is a feature — don't oversize.

**Motion**: `transition` at 150–200ms on hover/expand/focus only. Skeleton loaders
match the final layout. No layout animation on refetch.

**Depth**: cards are `rounded-xl border border-stone-200 bg-white shadow-sm`. Overlapping
marks get a 2px surface ring. Focus is `ring-2 ring-brand/20`.

## Primitives (`src/components/ui.tsx`)

Reuse these; extend rather than inline styles.

- `Button` — primary (brand) / secondary (outline); disabled dims; 150ms transition.
- `Input` — `w-full` by default (override width with `max-w-*`, a `w-*` loses to it);
  brand focus ring.
- `Card` — titled section with optional actions slot.
- `Badge` — pill; caller sets status color classes.
- `Skeleton` — pulsing placeholder; use instead of "Loading…" text, sized to the real content.
- `Spinner` — only for in-button pending states, never as a page loader.
- `useToast` / `<Toaster>` — transient feedback for mutations (created / deleted / error).

## States

- **Empty**: dashed border + one-line guidance + the primary action. Never a bare "no data".
- **Loading**: `Skeleton` rows matching the final layout. `Loading…` text is deprecated.
- **Error**: inline red text next to the control. Never `alert()`.
- **One-time secrets**: amber callout, monospace, "shown only once".

## Data viz (Analytics)

Single-hue terracotta for magnitude; text in ink colors, never the series color;
direct labels over legends for ≤4 marks; wide tables in an `overflow-x-auto` wrapper.

## Deferred (M7.2b)

- **Dark mode** — migrate hardcoded colors to CSS-variable semantic tokens
  (`bg-surface`, `text-ink`, `border-line`…), then `data-theme` toggle. Blocked on
  the token migration below.
- **Panel split** — move each tab from `app/page.tsx` into `components/panels/*.tsx`
  (started: `OnboardingWizard`, `SettingsPanel`). Do the color-token migration during
  the move so dark mode and the split land together.
