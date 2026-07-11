# Product videos with AI, in every language — recommended pipeline

Goal: demo/onboarding/feature videos for customers, generated and localized
with AI, cheap to re-render every time the console changes. The
recommendation is a **code-first pipeline orchestrated by Claude**, because
everything in this repo is already automatable (we drive the real console
headlessly today) — avatar-video SaaS is an optional layer on top, not the
foundation.

## The pipeline (v1)

```text
1 script      Claude writes the narration from ROADMAP/docs + the feature's UI
              → one YAML per video: scenes, on-screen actions, narration
2 localize    Claude translates narration per locale (fa/ar/de/…), keeping
              product terms in English; native-speaker review of the first few
3 capture     Playwright drives the real console against seeded demo data and
              records video (deterministic — re-run after every UI change)
4 voiceover   TTS per locale from the narration text
5 assemble    Remotion (React-defined video): recording + zoom/pan highlights,
              terracotta-branded intro/outro, burned or sidecar captions
6 publish     ffmpeg renders per-locale MP4s + SRT files → site / YouTube
```

Why this shape wins for us:

- **Re-renderable.** The console changes weekly; a recorded-by-hand video is
  stale in a month. Here, step 3 is a script — re-run it and every locale's
  video regenerates. Same philosophy as the measured-numbers rule in docs.
- **Script is the source of truth.** Narration, captions, and every language
  version derive from one YAML — no drift between what's said and shown.
- **No new vendor lock.** Steps 1–6 are code + two swappable APIs (TTS,
  optional avatar).

## Tools and how each integrates with Claude

| Step | Tool | Claude integration |
|---|---|---|
| Orchestration | **Claude Code** | Runs the whole loop; this repo pattern (headless console driving, RPC seeding) is already built |
| Script + translation | **Claude API** (`claude-sonnet-5` for volume, Fable for the flagship scripts) | Direct API; one prompt per video from docs + screenshots |
| Screen capture | **Playwright** (`recordVideo`) | Official **Playwright MCP server**, or plain scripts like `~/.cdp-pptr` — Claude writes the scenario per feature |
| Voiceover | **ElevenLabs** (multilingual, best quality) + **Azure Speech** (strongest Persian/Farsi neural voices) | ElevenLabs has an official **MCP server**; Azure via a thin REST call |
| Assembly | **Remotion** (video as React components) | No MCP needed — it's code, and Claude writes Remotion components very well; `npx remotion render` per locale |
| Captions | From the script directly (exact text) → SRT; **Whisper** only if transcribing external audio | Trivial codegen |
| Avatar presenter (optional) | **HeyGen** or **Synthesia** APIs — multi-language lip-synced presenter for intros | REST APIs; Claude generates the per-locale payloads |
| Music/sfx | Royalty-free library (Artlist etc.) | — |

## Multi-language specifics

- **Generate per-locale narration from one English master** — never chain
  translations. Claude handles fa/ar/tr/de/es well; keep UI terms
  ("segment", "journey") untranslated or add a per-locale glossary to the
  prompt so terminology stays consistent across videos.
- **Persian/Arabic**: use Azure Speech for TTS (clearly better fa-IR voices
  today; re-evaluate ElevenLabs quarterly), and make the Remotion caption
  component RTL-aware (direction + font: e.g. Vazirmatn) from day one.
- **Timing**: translated narration runs 10–30% longer than English — assemble
  video to the *audio* duration per locale (Remotion makes scene lengths a
  function of the voiceover file), rather than stretching audio to fit.

## What I'd build first

1. `video/` in this repo (or a `cdp-videos` repo): one `overview.yaml`
   (90-second product tour: ingest → live tab → segment → journey fires →
   mailhog email), the Playwright capture script, a Remotion project with the
   brand intro/outro, and a `task video:render -- locale=en` target.
2. English + Persian first (covers both LTR and RTL end to end), then add
   locales by adding narration files only.
3. Only after the pipeline proves out, evaluate HeyGen for a human-presenter
   intro — it's polish, not plumbing.

Rough cost at this scale: TTS pennies per video-minute; HeyGen/Synthesia are
the only meaningful line item (~$2–4/video-minute) and are optional; Claude
API cost is negligible for scripts. The main investment is the one-time
Remotion/capture setup — a few days — after which a new language is ~zero
marginal effort.
