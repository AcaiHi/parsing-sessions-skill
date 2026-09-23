# parse_session.py command manual (for subagents)

Run the script; don't read its source. Python 3.8+, stdlib only.

```bash
S=~/.claude/skills/parsing-sessions/scripts/parse_session.py
# PowerShell: $S="$HOME/.claude/skills/parsing-sessions/scripts/parse_session.py"
```

## Contents
- Range options
- Commands
- Behaviour and gotchas
- Errors

## Range options

Accepted by every command except `show` and `batches`:

| option | meaning |
|---|---|
| `--since X` / `--until X` | `2026-09-15`, `"2026-09-15 14:00"` (local time), or relative `7d` / `12h`. An `--until` date includes that whole day. |
| `--project SUBSTR` | match on the encoded project folder, e.g. `EvoPlayground`, `aco-nsp`. Non-ASCII path parts are `-`; use ASCII parts. |
| `--min-prompts N` | drop sessions with fewer than N typed prompts |
| `--include-current` | include the running session (hidden by default; detected as the newest interactive transcript, so a second open terminal may be hidden instead) |
| `--include-sdk` | also include `claude -p` / SDK sessions (hooks, scripts). Hidden by default: they are automated noise, often hundreds per day. |

`SESSION` = 8-char id prefix, full id, or path.

## Commands

| command | output | notes |
|---|---|---|
| `list [-n 20]` | header + one row per session: id, start, end (with weekday), prompts, project, title | `-n 0` = all. Newest first. |
| `prompts [--width 160]` | every typed prompt, oldest first: time (with weekday), session id, text | best raw input for "what did I do" |
| `files [-n 50]` | `count×  path  [session ids]`, most-edited first | Edit/Write/MultiEdit/NotebookEdit only; `sed`/`mv` via Bash are not seen |
| `skills` | Skill tool calls (with session ids) + typed slash commands | slash list includes built-ins (/clear, /model) |
| `search "regex" [-n 30]` | `id  time  role  context` | case-insensitive; typed prompts + assistant text only; `-n 0` = no limit. Mix languages: `"候選(集\|清單)\|candidate.?list"` |
| `stats [SESSION] [range]` | models, tokens per type, `Total tokens` (with/without cache reads), tool call counts, errors, prompts, API msgs/day | needs SESSION or `--since`/`--until`/`--project`; with SESSION + dates only that part is counted |
| `show SESSION -o FILE` | Markdown transcript | detail flags below; always write to a file, then Read it in chunks |
| `export DIR` | one `.md` per session + `DIR/INDEX.md` | only the part inside the range (header says `clipped to`); `--whole` for full sessions. Same detail flags as `show` |
| `coverage W [--digest F…]` | `ok` / `INCOMPLETE … missing: L…` / `NO PROMPT LOG` / `MISSING DIGEST` per part | checks each digest's `## Prompt log` cites the heading line of every `## 👤 User` in its raw range; exit 1 on any problem |
| `batches DIR [--budget 100000]` | batch list + `DIR/batches.json` (`[{batch, chars, items:[{file, lines:[a,b], chars}]}]`) | packs exported files into ≤ budget-char batches; sessions over budget are split into line ranges |

Detail flags for `show` / `export`: `--tools` (one line per tool call), `--results` (+ output, cut at `--max-result 1500`; Agent/Task results = subagent reports are never cut), `--thinking`, `--subagents`. Default = prompts + replies only.

## Behaviour and gotchas

- `list` includes a session if its active time **overlaps** the range; `export` writes only the in-range part (unless `--whole`) and skips sessions with nothing in range; `batches` reads only the files listed in `INDEX.md`. `prompts` / `files` / `skills` / `search` / range-`stats` count only records timestamped **inside** the range.
- So session counts differ by design: `list` counts sessions overlapping the range; `stats` "active sessions" counts only those with activity inside it. Don't treat the gap as an error.
- `prompts` / `files` / `search` print a `-- N …` total on stderr; with `-n`, rows are the top N of that total.
- Weekdays in the output are authoritative; copy them, never compute.
- Tokens: cache reads dominate totals; report both totals. Tokens cannot be split per tool.
- `stats` never includes subagent transcripts.
- Typed prompts exclude harness-injected user text (task notifications, compaction summaries, slash-command wrappers, `!` bash echoes).

## Errors

Bad date, bad regex, unknown or ambiguous id → exit 1 with a message saying what to fix. Ambiguous id lists candidates: rerun with a longer prefix.
