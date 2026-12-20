# GIF site

The product site for **GIF (Go Intelligent Fixer)**: Next.js 16, React 19, TypeScript, Framer Motion.

```powershell
cd site
npm install
npm run dev      # http://localhost:3000
npm run build
```

`reference/index.html` is the earlier self-contained static version of this page, kept only as a visual reference.

## The direction

**Framed dark.** A near-black canvas (`#050506`), light ink type, and dashed page rails that frame every section. Product shots (the live terminal, the TUI demo, the install commands) sit inside a framed shell: a faint translucent outer container with a hairline and a darker window inside, the way a device mock frames a screen. Mint (`#3ee6b4`) means one thing only: healing. Primary actions are ink (light), not mint, and only the hero CTA glows.

References studied: Aceternity UI (framed product shell, asymmetric hero), 21st.dev (very tight display type), Designeer (dashed rails, sentence-case sidebar labels), Recent (media-first tiles with captions underneath).

- **Display:** Geist 600, tracking -0.045em to -0.055em, line-height under 1.
- **Emphasis:** one Instrument Serif italic phrase per headline, never more.
- **Body:** Geist 16-17.5px, muted `#a1a1aa`, max 56ch. Faint `#80808a` is for captions and meta only (about 5:1 on the canvas).
- **Code and terminal:** Geist Mono.
- **Labels:** sentence case with a small ink square. No uppercase mono kickers, no section numbers.
- **Alignment:** every section title is centered, hero included. No badges, pills or chip rows.
- **Corners:** 22px shells, 18px tiles, 8-10px controls. Inner panels follow the nested-radius rule (inner = outer − padding): 12px inside a shell (22 − 10), 10px inside a tile (18 − 8).

## Page order

1. **Hero**: centered two-line claim, lede and CTAs, then the live terminal framed with a session panel (todo, files, heal, budget), then four facts.
2. **What it does**: capability tiles, each a clean media panel with the caption underneath, on a 7/5, 4/8, 4/4/4, 7/5, 7/5 grid.
3. **Self-healing**: centered head over the L0-L5 ladder, with a scroll-linked mint line.
4. **Sleep cycle**: six steps in a hairline grid.
5. **See it run**: the real TUI demo in a shell.
6. **Providers**: centered head over a six-column hairline grid.
7. **Install**: Go, release and source tabs in a shell.
8. **Footer**: closing CTA, link groups, legal line, then an oversized low-contrast `gif` wordmark dissolving into the canvas.

A separate **/docs** page lists every design document, renders the markdown, filters by search, and copies either the raw markdown or a ready-to-paste prompt for Claude, ChatGPT, Gemini or any other model.

## Details that are real

- The hero terminal is a working shell: it accepts commands (`gif doctor`, `gif providers`, `gif models`, `gif privacy`, `gif sleep`, `gif improve`, `gif skills`, `gif eval`, `gif update`, `gif acp`, `gif run -tui`, `help`, `ls`, `pwd`, `clear`), supports tab completion, command history with the arrow keys, `Ctrl+C` to cancel and `Ctrl+L` to clear. It boots with a scripted session and stops looping as soon as you type.
- Install tabs animate their underline with a shared `layoutId` and swap panels through `AnimatePresence`.
- Provider cells and capability tiles stagger in on scroll.
- Cards (capability tiles, sleep steps, benchmark stats, anything with `data-glow`) carry a faint cursor light: one delegated `pointermove` listener in `PointerGlow` writes `--mx`/`--my`, and a pseudo-element under the content fades in on hover. Off on touch devices.
- The nav highlights the section in view and collapses into an animated menu below 820px.
- Docs search focuses with `/`, Esc clears, and the pager walks the whole set.
- Copy buttons report success, and a custom 404 exists.

## Motion

All motion is Framer Motion or CSS transitions on `transform` and `opacity`, with shared presets in `lib/motion.ts` (one ease-out; section reveals travel 10px in 0.55s; the hero keeps its slower premium rise): headline line stagger, scroll reveals, the healing line's `useScroll` + `useSpring`, the docs panel transition, and the hero line rise. `MotionConfig reducedMotion="user"` and the CSS media query collapse everything to a static final state.

## Accessibility

Semantic landmarks, skip link, visible focus rings, real tab semantics with arrow keys, `aria-live` for terminal and copy status, labeled search and terminal input, and WCAG AA contrast (light ink on the dark canvas, muted text at 5:1 or better, `color-scheme: dark` so native controls match).
