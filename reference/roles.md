# Subagent roles

Each `session-reader` subagent is dispatched with one role, a date range, and a work dir `W`
(`<scratchpad>/sessions/<task>/`). `S` = `~/.claude/skills/parsing-sessions/scripts/parse_session.py`.

## Contents
- prep — export + batch plan + side data
- reader — one batch → one digest per session
- merger — digests → brief.md
- section — digests of one project → detailed section notes
- lookup — answer one follow-up question
- Digest format
- Brief format

## prep

Run, with the range (`--since … --until … [--project …]`) on every command except `batches`:

```bash
python $S export W/raw --min-prompts 1 --tools --results --max-result 300
#   clipped to the range; tool calls + tool output (300 chars each) + subagent reports in full
python $S batches W/raw                          # writes W/raw/batches.json
python $S prompts  > W/prompts.txt
python $S files -n 0 > W/files.txt
python $S stats    > W/stats.txt
python $S skills   > W/skills.txt
```

If `batches` reports more than 40 batches, rerun it with `--budget 150000`.
**Return:** `sessions: N, batches: B` and the path to `W/raw/batches.json`. Nothing else.

## reader

Input: one batch entry from `batches.json` (files + line ranges). For each item, Read exactly that line range (in chunks if needed) — no more, no less.
Write one digest per item to `W/digests/<8-char id>[-L<first line>].md` in the Digest format.
**Preserve, don't summarize away**: the digest is the permanent detailed record — later steps read it instead of the raw file. Keep reasoning, the user's own wording on requests and decisions, rejected options and why, exact numbers, names, file paths, error messages. Length scales with content (typically 20–50% of the source for long sessions and more for short ones); a 2-hour design discussion deserves a long digest, a 3-prompt session a short one.
Every bullet ends with its source line(s) in the raw file: `(L1234)` or `(L1234–1260)`.
**Prompt log is mandatory and complete**: every `## 👤 User` heading in your range gets one entry, `- (L<heading line>) "<prompt text verbatim>"` — no skipping, no merging (long prompts: first ~300 chars + `…`).
**Before returning**, run `python $S coverage W --digest <your digest paths>`; if it exits 1, add the missing prompts and rerun until it passes.
If a range starts mid-session, note it (`part: lines X–Y`); don't guess what came before.
**Return:** one line per digest: `<path> — <project> — <one-line gist>`.

## merger

First run `python $S coverage W`. If it exits 1, stop and return its output — the main agent re-dispatches readers. Otherwise:
Input: all files in `W/digests/`, plus `W/stats.txt`, `W/files.txt`, `W/skills.txt`, `W/prompts.txt`.
Write `W/brief.md` in the Brief format. The brief is an **overview and index, not a replacement**: detail stays in the digests. Every bullet cites its digest(s) as `[id]`; never paraphrase a detail you can instead point to. Target 5–10k chars.
If there are more than 40 digests, the main agent may instead give you one project's digests and ask for `W/brief-<project>.md`; a final merger then combines those.
**Return:** the path and a ≤ 10-line overview (projects, headline outcomes).

## section

Input: a project (or topic) and its digest paths (from the brief's Session index), plus the output's purpose (e.g. "weekly report slides").
Read those digests completely. Write `W/sections/<project>.md`: goal → what was done (chronological) → key decisions with reasons → numbers → artifacts → open items, keeping concrete details and the user's own words. Cite `[id Lxxx]`. Read the cited raw lines if a digest is ambiguous.
**Return:** the path and 3 lines: headline, strongest number/result, main open item.

## lookup

Input: a question, a work dir `W`, plus session ids or a search term (quick answers have no digests yet). Look in this order: `W/digests/<id>*.md` → the raw lines they cite in `W/raw/` → grep `W/raw/*.md` → `show <id> -o W/lookup-<id>.md` / `search`.
**Return:** the answer (≤ 20 lines) with session ids and quoted key lines. Say "not found" rather than guess.

## Digest format

```markdown
# <session title>  (<8-char id>)
- project: <encoded dir> · time: <start → end, with weekdays> · part: <all | lines X–Y> · raw: <raw file path>
## Goal
<what the user was trying to do, in their words where possible> (L…)
## Prompt log
- (L<heading line>) "<every typed prompt, verbatim, in order>"
## Timeline
1. <what happened, in order: request → approach → result; include reasoning and turning points> (L…)
2. …
## Decisions
- <decision> — <reason> — rejected: <alternatives and why> (L…)
## Outcomes & numbers
- <concrete results, metrics, benchmarks, before/after — including those in tool output and subagent reports> (L…)
## Artifacts
- <files, commits, decks, URLs produced or heavily changed> (L…)
## Open / next
- <unfinished items, blockers, stated next steps> (L…)
```

Empty section → `- none`. No cap on bullets; cut only true repetition and chit-chat.

## Brief format

```markdown
# <range> work brief
## Overview            — 5–8 bullets: the period in one glance, each citing [ids]
## By project          — per project: goal, outcomes, decisions, open items; cite ids
## Timeline            — per day (weekday from output): 1–3 bullets
## Numbers             — sessions, prompts, tokens (total with/without cache reads), top tools, files changed (from stats/files)
## Skills used         — from skills.txt, built-in slash commands excluded
## Open threads        — everything unfinished, with ids
## Session index       — | id | date | project | title | digest path | raw path | digest size |
```

The Session index is what makes follow-up lookups cheap: keep every session in it.
