# UI/UX roadmap — making the product feel designed

A prioritised TODO for visual craft across the **console**, the **marketing
site**, **docs**, and **video**, plus the tools to do it with. Grounded in the
existing design language ([web/DESIGN.md](../../web/DESIGN.md)): terracotta on
warm stone, Hanken Grotesk + JetBrains Mono, semantic color tokens, dark mode.

## One honest caveat before the list

You asked for "a lot of visuals in the main path of the web app." I'd apply
that **selectively**, because the console is a dense operational tool — the
same decoration that makes a landing page sing makes an ops console slower to
read. The rule that follows from DESIGN.md:

| Surface | Visual investment |
|---|---|
| Marketing site, landing, docs | **High** — hero art, screenshots, motion, video |
| Console: onboarding, empty states, dashboards, journey builder | **High** — this is where visuals genuinely help comprehension |
| Console: tables, audit log, delivery log, live feed | **Low** — density, scanability, `tabular-nums`. Decoration here costs users time |

Everything below respects that split. The goal is "obviously crafted," not
"busy."

---

## P0 — Highest impact per hour

- [x] **Add an icon set — `lucide-react`.** The console currently ships *zero*
      icons, which is the single biggest reason it reads as plain. Icons on
      tabs, empty states, buttons, and status badges. Stroke 1.5–2px to match
      the type weight; never icon-only for destructive actions.
- [x] **Add motion — `motion` (formerly Framer Motion).** See the motion
      section below for exactly where. Must respect `prefers-reduced-motion`.
- [x] **Design the empty states properly.** (Segments, Campaigns, Journeys, Audit, Settings, Overview done; remaining panels follow the same pattern.) Every tab's first-run view is a
      new user's first impression. Each gets a small brand-palette spot
      illustration (custom SVG), one line of guidance, and the primary action.
      Segments/Journeys/Campaigns matter most.
- [x] **A real dashboard as the console landing view.** Today the first screen
      is "Sources & keys" — a config page. Replace with an overview: events
      today (sparkline), active segments, campaigns sending, recent deliveries,
      pipeline health. This is the "main path" visual upgrade with the highest
      payoff.
- [x] **Automated product screenshots** (`scripts/screenshots.js`, puppeteer-core — reused the existing headless-Chrome setup rather than adding Playwright). We already drive the
      console headlessly. Script it to capture the key screens in light + dark
      at 2×, and commit them as the source for the landing page and docs. Means
      marketing images can never drift from the product.

## P1 — The journey/segment builders (your most demo-able screens)

- [x] **Visual journey canvas** — `components/journey/JourneyCanvas.tsx`
      (React Flow, dynamically imported so it stays out of the first-load
      bundle). Renders the stored definition itself, so the diagram is exactly
      what the worker executes. Custom send/wait/branch/end nodes on the design
      tokens, `yes`/`no` branch arms, humanised waits ("2 days"), and a live
      preview beside the builder fed by the same compiler that builds the save
      payload. Read-only for now — editing stays in the linear builder, which
      is faster for the common few-step case. Drag-to-edit is the follow-up.
- [x] **Segment rule builder polish** — condition chips that read as a sentence
      ("Matches users where **email** exists, and **did** checkout ≥2× in 30d")
      plus a debounced live audience estimate. Backed by a new
      `PreviewSegment` RPC that counts matches without saving the segment or
      touching membership, sharing the evaluator's `Match` path so the estimate
      can never diverge from what evaluation would materialise.
- [x] **Charts consistency pass** — `components/charts.tsx` provides `BarRow`,
      `ColumnChart` and `QuotaBar`; the analytics funnel, overview volume chart
      and plan-usage chart now share one grammar (single-hue terracotta,
      direct labels, `tabular-nums`, status colour only where it means
      something). Still hand-rolled: these are simple magnitude comparisons,
      and a charting library's bundle cost is only worth paying where
      interaction earns it.

## P2 — Marketing site + landing page (`cdp-site`)

- [ ] **Hero** — one sentence on what the CDP does, a product screenshot or
      short looping demo, two CTAs (Start free / Book a demo).
- [ ] **"How it works" scroll narrative** — the event's journey (ingest →
      identity → segment → campaign) revealed on scroll. This is where big
      motion belongs.
- [ ] **Feature sections with real screenshots** (from the P0 Playwright
      pipeline), not mockups.
- [ ] **Pricing page** wired to the actual plans in the billing service, so
      pricing can't drift from what the platform enforces.
- [ ] **Social proof scaffolding** — logo wall, quote, metric cards. Leave
      placeholders rather than inventing customers.
- [ ] **OG images per page** — generate with `@vercel/og` at build time.
- [ ] **Lighthouse ≥ 95** on performance/SEO/a11y for the landing and a blog
      post.

## P3 — Documentation site

- [x] **Docs site with Fumadocs** — standalone app (`~/Workspace/cdp-docs`):
      introduction, quickstart, concepts, SDKs (web/mobile/server), HTTP API,
      MCP, self-hosting, and a **Migrate** section (WebEngage / Segment-
      compatible + historical backfill). Orama search, dark mode, per-page OG
      images, llms.txt. Verified: build clean (48 pages), search returns
      highlighted results, pages render with zero errors.
- [x] **Copy-paste-first quickstart** — curl + web SDK snippet on the
      quickstart page; per-platform SDK pages.
- [ ] **Diagrams** — the architecture and event-flow Mermaid diagrams already
      in `docs/architecture` render natively; style them to the brand palette.
- [ ] **Embedded screenshots + short clips** from the same automated pipeline.

## P4 — Photo, illustration, video

- [ ] **Illustration system** — a small set of custom SVG spots (empty states,
      onboarding, error/404) in the terracotta/stone palette. Consistency
      matters more than volume; 6–8 well-made spots beat a stock library.
- [ ] **Avoid generic stock photography.** For a developer/marketer tool it
      reads as filler. Prefer product UI, diagrams, and illustration.
- [ ] **Product tour video (90s)** — the pipeline is already specified in
      [VIDEO_PIPELINE.md](../marketing/VIDEO_PIPELINE.md): Claude writes the
      script, Playwright captures the real console, ElevenLabs/Azure does
      voiceover, Remotion assembles. Ship English + Persian first (proves LTR
      and RTL).
- [ ] **Short loops for the landing page** — 5–10s silent MP4/WebM of a
      journey firing, a segment updating live. Higher converting than static
      hero images.

## P5 — MCP and integrations ("work with the tools people already use")

- [ ] **Publish MCP client setup for the popular clients** — Claude Desktop,
      Claude Code, Cursor, Windsurf, VS Code. One copy-paste config block each;
      the server already exists (`cmd/mcp`) with per-tenant tokens.
- [ ] **Console: one-click MCP config.** In Settings, next to the token, render
      the ready-to-paste JSON with the token already in it. Removes the most
      annoying setup step.
- [ ] **An integrations directory page** (site + docs) — even where an
      integration is "send events via SDK/webhook," naming the tools
      (Shopify, WooCommerce, Segment-compatible, Slack, Zapier/n8n) is how
      people find you in search.
- [ ] **Slack alerts** as the first true outbound integration — journey/campaign
      failures and quota warnings into a channel. Small, and immediately useful.
- [ ] **Demo video of the MCP flow** — "create a win-back campaign for users
      inactive 30 days" typed into Claude, executing against the CDP. This is
      the most differentiated thing the product does; it should be on the
      landing page.

---

## Motion: where it earns its place

Add motion only where it communicates. Everything 150–250ms, ease-out, and
gated behind `prefers-reduced-motion`.

- [ ] **Live tab** — new event rows slide/fade in. Motion *is* the message here.
- [ ] **Tab + panel transitions** — 150ms cross-fade; no layout shift.
- [ ] **Skeleton → content** — fade, never pop.
- [ ] **Toasts / modals** — slide + fade with a spring.
- [ ] **Dashboard stat tiles** — count-up **on first load only**. DESIGN.md is
      explicit: never animate on data refetch — a number jumping every poll is
      noise, and it makes the app feel unstable.
- [ ] **Journey canvas** — animate node connections and the run-progress path.
- [ ] **Landing page** — scroll-triggered reveals, parallax hero. Big motion
      belongs here, not in the console.

**Do not animate:** table rows on refetch, the audit log, delivery log, or
anything a user scans repeatedly.

## Accessibility (non-negotiable, cheap if done now)

- [ ] Contrast ≥ 4.5:1 for text in **both** themes (the token palette makes
      this checkable once).
- [ ] Visible focus rings everywhere (`ring-2 ring-brand/20` already in the
      primitives).
- [ ] Full keyboard paths through the builders; `Esc` closes overlays.
- [ ] Status never conveyed by colour alone — always a label (already the rule).
- [ ] `prefers-reduced-motion` honoured globally.
- [ ] RTL support in the type/layout system if Persian is a target market.

## Tool summary

| Need | Pick | Why |
|---|---|---|
| Icons | **lucide-react** | Consistent stroke, tree-shakeable, huge set |
| Motion | **motion** (ex-Framer Motion) | The React standard; layout animations, reduced-motion support |
| Journey canvas | **React Flow** | Purpose-built node graphs; pan/zoom/edges solved |
| Charts (when needed) | **Recharts** | Only where interaction earns the bundle |
| Screenshots | **Playwright** | Already in use; keeps marketing assets always-current |
| Video | **Remotion** + Playwright + ElevenLabs/Azure TTS | See VIDEO_PIPELINE.md |
| Docs site | **Fumadocs** | Next.js-native MDX with search |
| OG images | **@vercel/og** | Per-page social cards at build time |
| Illustration | Custom SVG in brand palette | Consistency beats stock volume |

## Suggested order

**P0 first** — icons, motion, empty states, and the dashboard change how the
product feels for a few hours' work each, and the screenshot pipeline makes
every later surface (landing, docs, video) cheaper to keep current. Then P1
(the builders are what you demo), then P2/P3 together (landing + docs share
the same assets), then video.
