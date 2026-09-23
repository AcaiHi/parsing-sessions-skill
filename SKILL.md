---
name: parsing-sessions
description: Builds a complete, source-cited picture of past Claude Code work by fanning out subagents over the local transcripts (~/.claude/projects/*/*.jsonl) — a full "brief" of everything done in a period (input for weekly reports, HTML slide decks, retros), follow-up lookups into specific sessions, plus quick answers on token/tool usage, files changed, skills used, and bulk Markdown export. Use when the user asks about earlier sessions or a time period, e.g. "我要做這禮拜的週報 (html slide)", "上週做了什麼", "上次我們討論…的結論", "用了多少 token", "改了哪些檔案", "哪些 skill 有用到", "匯出對話", "session history", "weekly report from my sessions". Pairs with a slide/report skill: this skill gathers the facts, the other renders them. Not for recording today's progress or handoff notes (use project-status / /work) and not for resuming a session (that is `claude --resume`).
---

# Parsing Sessions

**Main agent: never run the script or open transcripts yourself.** Dispatch `session-reader` subagents (Opus, low effort — defined in `~/.claude/agents/session-reader.md`; if missing, use `general-purpose` with `model: "opus"`). You plan, dispatch, and read only the final brief or answer.

The skill is used at two moments:

| Moment | Example | Flow |
|---|---|---|
| **1. Deep read** — before producing something from a period | "我要做這禮拜的週報 html slide", "寫上週回顧" | prep → readers (parallel) → merger → you read `brief.md` → hand off to the output skill |
| **2. Follow-up** — while producing it, a detail is missing | slide needs the benchmark number from Tuesday | one `lookup` subagent using the brief's Session index |

Quick questions (one number or one fact) → see [Quick answers](#quick-answers).

## Moment 1: Deep read

```
Deep read progress:
- [ ] 1. Dates resolved and stated; work dir W = <scratchpad>/sessions/<range>/
- [ ] 2. prep subagent returned N sessions / B batches
- [ ] 3. B reader subagents dispatched (parallel), all digests written
- [ ] 4. merger passed `coverage` and wrote W/brief.md
- [ ] 5. Read brief.md yourself
- [ ] 6. section subagents wrote W/sections/*.md; hand them to the output skill
```

1. **Dates**: turn time words into absolute dates (today's date is in context): 這禮拜 = Mon → today, 上週 = previous Mon–Sun, 這個月 = 1st → today. Tell the user the range.
2. **prep** — one subagent: `role: prep, range: --since <d1> --until <d2>, W: <path>`. It exports the in-range part of every session and writes `W/raw/batches.json` (≤ 100k chars per batch; the script splits big sessions).
3. **readers** — one subagent per batch, **all in a single message** (if B > 15, send in waves of 15). Each dispatch: `role: reader, W: <path>, batch: <paste that batch's JSON entry>`. Never give one reader more than one batch.
4. **merger** — one subagent: `role: merger, W: <path>`. It first runs the `coverage` check (every typed prompt must appear in a digest). If it returns missing prompts or digests instead of a brief, re-dispatch a reader for just those items, then the merger again. More than 40 digests → one merger per project first (`brief-<project>.md`), then a final merger over those.
5. **Read `W/brief.md`** fully — it is your map of the period (overview + index), not the detail.
6. **Detail without flooding your context**: for each project/section the output needs, dispatch a `role: section` subagent (all in one message) that reads that project's digests and writes `W/sections/<project>.md` — full, slide-ready detail with `[id]` citations. Hand those paths to the output skill (or have its subagents read them). You never load digests yourself.

Nothing is filtered, only organised: the export keeps tool calls, tool output (300 chars each) and subagent reports in full; every typed prompt is copied verbatim into a digest and a script verifies it; every digest line cites its raw line. Three layers on disk — brief → digests → raw — each pointing to the next.

Subagents return only paths and one-liners; don't ask them for content in their reply.

## Moment 2: Follow-up

Dispatch one subagent: `role: lookup, W: <path>, question: <what you need>, sessions: <ids from the brief's Session index>`. It reads the session's digest, then the raw lines it cites, so it's fast and exact. Several independent questions → several lookups in one message. No brief exists yet → run moment 1, or for a single fact, a lookup with a search term.

## Quick answers

One subagent, `role: lookup`, with a work dir `W: <scratchpad>/sessions/lookup/` and the command(s) to run; answer from its reply.

| User asks | Command(s) for the subagent |
|---|---|
| 上次討論 X 的結論 | `search "<X in zh + en>"`, then `show <best id>`; return conclusion + decisions + id |
| 用了多少 token | `stats --since … --until …`; return totals with/without cache reads, output, top tools |
| 改了哪些檔案 | `files -n 0 --since … [--project …]`; return grouped by project |
| 哪些 skill 有用到 | `skills --since …` + `ls ~/.claude/skills`; return used vs never used |
| 匯出對話 | `export <dir> --since … --until …` (`--whole` for full sessions); return folder + INDEX.md |

## Reference (for subagents; you don't need to read these)

- [reference/roles.md](reference/roles.md) — what each role does, digest and brief formats
- [reference/commands.md](reference/commands.md) — script command manual
- [reference/transcript-format.md](reference/transcript-format.md) — raw `.jsonl` record format
