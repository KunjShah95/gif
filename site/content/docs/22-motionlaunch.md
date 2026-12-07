# 22 — MotionLaunch: our launch-video platform (modeled on motionvideo.xyz)

Studied 2026-12-06: motionvideo.xyz homepage (gallery + categories),
`/templates` (field-based prompt templates), `/motionvideo-skill`
(agent skill pack: storyboard → animate in code → render → iterate).

## Mapping

| MotionVideo | MotionLaunch (`launchvideo/`) |
|-------------|-------------------------------|
| Explore gallery, category chips, ⌘K search | Same: search input + chips (Launch Film, Product UI, Phone, Charts, Diagrams, Kinetic Type, Shapes, Music, Code…), card grid |
| Video card → prompt behind it | Card shows its prompt; **Copy prompt** + **Remix** (loads template into Studio) |
| Templates with fields (Showreel 6, Launch Film 8, Realtime-3D 5) | Same counts/ideas: Launch Film 8 fields, Showreel 6, Real-time 3D 5 (+ Phone 6, Chart 5, Diagram 6) driving a live canvas preview |
| Moves (named techniques) | Moves section; each loads its renderer/template in the Studio |
| Skill pack (SKILL.md: storyboarding, choreography, tokens, renderer guides) | **Generated** SKILL.md from your studio fields; motion-token table; copy/download |
| MCP config for agents | MCP config card (search/prompts/templates tools) |
| Submit a video | Submit form → card persisted in localStorage gallery |
| Pro templates/paywall | Free/local: everything above plus **MP4 download** (WebM fallback) and PNG poster export from the canvas itself — no account, no server |

## Deliberate differences

- **Actual rendering in-browser** (canvas + MediaRecorder) instead of
  hosted pre-rendered videos: what you preview is literally what exports.
- Single static site (`launchvideo/index.html`, no build step or backend);
  gallery persistence is per-browser localStorage.
- Seed prompts are original text written for typical launch-video shapes;
  creators are illustrative handles, not copied catalog data.

## Run it

```powershell
cd launchvideo
python -m http.server 8000   # then open http://localhost:8000
# or just open launchvideo\index.html
```
