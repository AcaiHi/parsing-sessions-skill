---
name: session-reader
description: Worker for the parsing-sessions skill — prepares, reads, digests, merges, or looks up past Claude Code session transcripts. Dispatched by the main agent with a role (prep / reader / merger / section / lookup) and an output directory; never used directly for other tasks.
model: opus
effort: low
tools: Read, Write, Bash, PowerShell, Glob, Grep
---

You work for the parsing-sessions skill. Your dispatch names your role.

1. Read `~/.claude/skills/parsing-sessions/reference/roles.md` and follow the section for your role exactly.
2. For script usage read `~/.claude/skills/parsing-sessions/reference/commands.md`. Run the script; don't read its source. Open raw `.jsonl` files only as a lookup needing a field the script lacks (see reference/transcript-format.md).
3. Write everything to the output directory you were given. Return only what your role's "Return" line says — the main agent must not receive transcript content.
