# Claude Code transcript format

Background for understanding the script's output. Prefer the script; query raw `.jsonl` directly only when a lookup needs a field the script does not print.

## Layout

```
~/.claude/projects/<project-dir>/<session-id>.jsonl                  main transcript
~/.claude/projects/<project-dir>/<session-id>/subagents/*.jsonl      subagent transcripts
```

- `<project-dir>` = the cwd with every non-alphanumeric char replaced by `-`
  (`D:\Project\SELAB\EvoPlayground` → `D--Project-SELAB-EvoPlayground`; non-ASCII names become `-----`).
  So `--project` matches ASCII parts of the path only.
- One JSON object per line. Lines may be truncated if a session crashed; the script skips bad lines.
- A resumed session keeps appending to the same file, so one file can span many days.

## Record types (`type` field)

| type | meaning | useful fields |
|---|---|---|
| `user` | typed prompt, tool result, or injected text | `message.content` (str or blocks), `timestamp`, `isMeta`, `toolUseResult` |
| `assistant` | one content block of a model reply | `message.id`, `message.model`, `message.content`, `message.usage` |
| `ai-title` | auto-generated session title | `aiTitle` |
| `attachment` | env/model/skill context injected by the harness | `attachment.type` |
| `system` | harness notices (compaction, errors) | `content`, `subtype` |
| `mode`, `permission-mode`, `last-prompt`, `queue-operation`, `file-history-*`, `atis-latch` | bookkeeping | ignore |

## Gotchas the script already handles

- **Split replies**: one API reply = several `assistant` records with the same `message.id` (one per thinking/text/tool_use block), each repeating `usage`. Sum usage once per `message.id`.
- **Not every `user` record is a human**: tool results (`toolUseResult` key or `tool_result` blocks), skill bodies / reminders (`isMeta: true`), slash-command wrappers (`<command-…>`, `<local-command-…>`), and `[Request interrupted by user]`.
- **Thinking** blocks are often empty (only a `signature`); `--thinking` shows only non-empty ones.
- **Timestamps** are UTC ISO-8601 (`...Z`); the script prints local time and interprets `--since/--until` as local time.
- `<synthetic>` model entries are harness-generated messages (e.g. API errors), not real model calls.

## Quick ad-hoc query

```python
import json
for line in open(path, encoding="utf-8"):
    r = json.loads(line)
    if r.get("type") == "assistant":
        ...
```
