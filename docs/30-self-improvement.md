# Self-improvement: skills, memory, reflection, and the gated loop

GIF learns in four layers. Everything is plain text under `<workspace>/.gif`,
versioned, inspectable and reversible. Learning is **off for scripted/fake
models** (so tests stay deterministic) and can be disabled with `GIF_LEARN=off`
or `-ablate learn`.

## 1. Skills (procedural memory)

After a non-trivial task the agent saves a repeatable procedure with
`skill_manage(create)` → `.gif/skills/<name>/SKILL.md` (frontmatter + steps).
Future runs see only a one-line **index** of relevant skills (progressive
disclosure: tokens stay low) and load the full text with `skill_view`.

- `patch` fixes a skill that was wrong; `edit` rewrites; `rollback` restores the
  previous version (every change archives the old one in `history/`).
- Each run that loaded a skill credits or debits it with the verified verdict.
  Skills that keep failing are flagged ⚠ in the index and become the first
  targets of reflection.
- `gif skills [list|view|rm|rollback NAME]` manages them from the CLI.

## 2. Memory and session search

- `memory(add|replace|remove|list, scope=project|user)`: curated durable facts
  (`.gif/memory.md`, and `~/.gif/user.md` or `$GIF_HOME/user.md` for *you*).
  Capped (300 chars/entry, 3000 total) and injected as a snapshot at run start.
- `session_search(query)`: keyword search over past run transcripts, fully local.

## 3. Post-run reflection

After a real-model run that was non-trivial (≥5 tool calls, healed, failed, or
used a skill), one extra model call reviews the trajectory and proposes skill /
memory edits as JSON. Edits go through the same validators as the tools.
Reflection never rewrites the playbook; only the gated loop below may.

## 4. `gif improve`: gated recursive self-improvement

```
gif improve -real -provider P -model M -rounds 3 [-only ids] [-evolve=false]
```

Each round: run the golden tasks → the model proposes edits (skills, memory,
`.gif/playbook.md`) from the failures → re-run → **keep the edits only if the
score improved** (more passes, or equal passes ≥5% cheaper), otherwise restore
the exact previous state. Every attempt is journalled to
`.gif/improve/journal.jsonl`.

**Recursion:** after repeated rejections the improver rewrites *its own*
instructions (meta prompt, `.gif/improve/meta.json`). A rewrite that performs
worse than its predecessor is reverted automatically, so the improver can only
get better at improving.

## Safety

- Every write is scanned: secrets (API keys, tokens, private keys) and
  prompt-injection phrases are refused. Skills are re-scanned on **load**, so a
  `.gif/skills` folder planted in a cloned repo cannot smuggle instructions.
- Skill names are `[a-z0-9-]` only (no path traversal); size caps everywhere.
- Learning tools can only touch `.gif` (and `user.md`), never source files.
- Gating means a bad idea costs one eval pass, not a regression.

## Visibility and upkeep

- The TUI transcript shows `🧠 learned: …` (or `refused: …`) after a run;
  `/skills` and `/memory` open read-only views of skills (with ✓/✗ record and
  the playbook) and memory.
- **Curator:** `gif skills curate [-dry]` (also run by `gif sleep` and
  `gif improve`) retires skills that keep failing (≥3 uses, more failures than
  successes) and the weaker of near-duplicate pairs. Retired skills move to
  `.gif/skills-archive/`, never deleted.
- Attaching images to a model that the catalogue lists as non-vision prints a
  warning instead of silently dropping them.

## Previewing, approving and scheduling `gif improve`

- `gif improve -real -dry-run` asks for one proposal, prints a **unified diff**
  of exactly what it would change (skills, memory, playbook, shared user memory
  — refused edits are listed too) and stops: nothing is applied or evaluated.
- `-confirm` shows each round's diff and asks `[y/N]` before applying it.
- `-if-due 24h` runs only if the last run is older than that (cron-friendly);
  `-every 24h` keeps one process alive and improves on that interval.
  `gif improve -schedule-help` prints cron / systemd / Task Scheduler snippets.
  GIF never installs a schedule itself: a recurring job spends model tokens, so
  that stays your decision. Runs are locked (no two at once, stale locks expire
  after 3 h) and journalled; add `-max-usd` to cap per-task spend.

## Sharing skills between projects

```
gif skills export [-o pack.json] [NAME...]   # all skills when no names given
gif skills import pack.json [-overwrite]
```

Bundles carry content only (no local pass/fail record: stats are earned per
project) plus a SHA-256 checksum that catches corruption or edits. A checksum is
not a signature, so every imported skill goes through the same secret and
prompt-injection scan as the agent's own writes and is refused if it fails.
Existing skills are kept unless `-overwrite` (the old version is archived and
`gif skills rollback NAME` restores it).
