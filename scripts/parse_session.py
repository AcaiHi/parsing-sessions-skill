#!/usr/bin/env python3
"""Parse Claude Code session transcripts (~/.claude/projects/<project>/<id>.jsonl).

Commands:
  list    [range] [-n N]                      sessions: id, start, end, prompts, project, title
  show    SESSION [--tools] [--results] [--thinking] [--subagents] [-o FILE]
                                              one session as Markdown
  export  OUTDIR [range] [show options]       sessions as Markdown files + INDEX.md
  stats   [SESSION] [range]                   token usage, tool counts, duration (aggregate if no SESSION)
  search  PATTERN [range] [-n N]              regex search over prompts and assistant text
  prompts [range]                             typed user prompts, oldest first
  files   [range]                             files changed by Edit/Write, with sessions
  skills  [range]                             Skill tool calls + slash commands
  batches DIR [--budget CHARS]                split an export dir into reading batches (batches.json)
  coverage W [--digest FILE...]               verify digests cite every typed prompt (exit 1 if not)

range = [--project SUBSTR] [--since DATE|7d] [--until DATE] [--min-prompts N] [--include-sdk] [--include-current]

SESSION = full path, session id, or a unique id prefix.
"""
import argparse, collections, datetime as dt, glob, json, os, re, sys

ROOT = os.path.join(os.path.expanduser("~"), ".claude", "projects")
TS_FMT = "%Y-%m-%d %H:%M"
DAY_FMT = "%Y-%m-%d %a %H:%M"  # with weekday
EDIT_TOOLS = {"Edit", "Write", "MultiEdit", "NotebookEdit"}  # tools that change files
SUBAGENT_TOOLS = {"Agent", "Task"}  # tools whose result is a subagent's final report
# user-role text written by the harness, not typed: slash-command wrappers, interrupts,
# background-task notices, and `!` bash-mode echoes
INJECTED_PREFIXES = ("<local-command", "<command-", "[Request interrupted", "<task-notification",
                     "<bash-input", "<bash-stdout", "<bash-stderr")

sys.stdout.reconfigure(encoding="utf-8", errors="replace")


# ---------- records and time ----------

def iter_records(path):
    """Yield each JSON record of a transcript, skipping blank or truncated lines."""
    with open(path, encoding="utf-8", errors="replace") as f:
        for line in f:
            line = line.strip()
            if not line:
                continue
            try:
                yield json.loads(line)
            except json.JSONDecodeError:
                continue


def parse_ts(ts):
    return dt.datetime.fromisoformat(ts.replace("Z", "+00:00"))


def fmt(ts, pattern=TS_FMT):
    """Format an ISO timestamp string or a datetime in local time; '?' when missing."""
    if not ts:
        return "?"
    d = parse_ts(ts) if isinstance(ts, str) else ts
    return d.astimezone().strftime(pattern)


def parse_date(s, end=False):
    """'2026-09-01' / '2026-09-01 14:00' (local time) or relative '7d' / '12h'. With end=True a bare date covers the whole day."""
    if not s:
        return None
    m = re.fullmatch(r"(\d+)([dh])", s)
    if m:
        delta = dt.timedelta(**{"days" if m[2] == "d" else "hours": int(m[1])})
        return dt.datetime.now().astimezone() - delta
    try:
        d = dt.datetime.fromisoformat(s)
    except ValueError:
        sys.exit(f"Bad date {s!r}: use YYYY-MM-DD, 'YYYY-MM-DD HH:MM', or relative like 7d / 12h")
    if end and len(s) <= 10:
        d += dt.timedelta(days=1) - dt.timedelta(microseconds=1)
    return d.astimezone() if d.tzinfo is None else d


def in_window(ts, window):
    """True if the timestamp lies in (since, until); everything passes when the window is open."""
    since, until = window
    if since is None and until is None:
        return True
    if not ts:
        return False
    t = parse_ts(ts)
    return (since is None or t >= since) and (until is None or t <= until)


def records(path, window=(None, None)):
    """Records of one transcript that fall inside the window."""
    return (r for r in iter_records(path) if in_window(r.get("timestamp"), window))


def text_of(content):
    if isinstance(content, str):
        return content
    out = []
    for b in content or []:
        if b.get("type") == "text":
            out.append(b["text"])
        elif b.get("type") == "tool_result":
            out.append(text_of(b.get("content")))
    return "\n".join(out)


def is_human_prompt(rec):
    """True for a typed user prompt (not tool results, injected meta text, or command noise)."""
    if rec.get("type") != "user" or rec.get("isMeta") or rec.get("isCompactSummary") or "toolUseResult" in rec:
        return False
    c = rec["message"].get("content")
    if isinstance(c, list) and any(b.get("type") == "tool_result" for b in c):
        return False
    text = text_of(c).lstrip()
    return bool(text) and not text.startswith(INJECTED_PREFIXES)


def tool_uses(rec):
    """(name, input) for each tool_use block of an assistant record."""
    if rec.get("type") != "assistant":
        return
    for b in rec["message"].get("content", []):
        if b.get("type") == "tool_use":
            yield b.get("name"), b.get("input") or {}


# ---------- sessions ----------

def sid(path):
    return os.path.basename(path)[:8]


def project_of(path):
    return os.path.basename(os.path.dirname(path))


def all_sessions(project=None):
    """Transcript paths, newest first."""
    files = glob.glob(os.path.join(ROOT, "*", "*.jsonl"))
    if project:
        files = [f for f in files if project.lower() in project_of(f).lower()]
    return sorted(files, key=os.path.getmtime, reverse=True)


def resolve(session):
    if os.path.isfile(session):
        return session
    hits = glob.glob(os.path.join(ROOT, "*", glob.escape(session) + "*.jsonl"))
    if len(hits) != 1:
        sys.exit(("No" if not hits else "Ambiguous") + f" session match for {session!r}"
                 + "".join(f"\n  {h}" for h in hits[:10]))
    return hits[0]


def entrypoint_of(path):
    """Entrypoint of the first record that has one ('cli', 'sdk-cli', …)."""
    for r in iter_records(path):
        if r.get("entrypoint"):
            return r["entrypoint"]
    return None


def current_session():
    """Best guess at the running session: the most recently written interactive (non-SDK) transcript."""
    for f in all_sessions():
        if entrypoint_of(f) != "sdk-cli":
            return f
    return None


def summary(path):
    title = first = start = end = entry = None
    n = 0
    for r in iter_records(path):
        entry = entry or r.get("entrypoint")
        if r.get("type") == "ai-title":
            title = r.get("aiTitle") or r.get("title") or title
        ts = r.get("timestamp")
        if ts:
            start = start or ts
            end = ts
        if is_human_prompt(r):
            n += 1
            first = first or text_of(r["message"]["content"])
    return dict(title=title, first=first, start=start, end=end, prompts=n, entrypoint=entry)


def sessions_in_range(a):
    """(path, summary) for sessions whose active time overlaps the window and pass the session filters."""
    since, until = a.window
    files = all_sessions(a.project)
    current = None if a.include_current else current_session()
    for f in files:
        if since and dt.datetime.fromtimestamp(os.path.getmtime(f)).astimezone() < since:
            break  # newest-first order: every remaining file was last written before the window
        if f == current:
            continue
        s = summary(f)
        if not s["start"]:
            continue
        if (since and parse_ts(s["end"]) < since) or (until and parse_ts(s["start"]) > until):
            continue
        if s["prompts"] < a.min_prompts:
            continue
        # sdk-cli = `claude -p` / Agent SDK runs (hooks, scripts), not interactive conversations
        if s["entrypoint"] == "sdk-cli" and not a.include_sdk:
            continue
        yield f, s


def in_range_records(a):
    """(session_path, record) for every in-window record of every matching session."""
    for f, _ in sessions_in_range(a):
        for r in records(f, a.window):
            yield f, r


def short(s, n=80):
    s = re.sub(r"\s+", " ", s or "").strip()
    return s if len(s) <= n else s[: n - 1] + "…"


def title_of(s, n):
    return short(s["title"] or s["first"], n)


# ---------- rendering ----------

def render_tool_input(name, inp):
    for key in ("command", "file_path", "pattern", "url", "query", "description", "prompt"):
        if key in inp:
            return f"`{name}` {key}: {short(str(inp[key]), 200)}"
    return f"`{name}` {short(json.dumps(inp, ensure_ascii=False), 200)}"


def render(path, a, out, window=(None, None), depth=0):
    """Append Markdown for one transcript (records inside the window only), then its subagents if requested."""
    h = "#" * (depth + 2)
    tool_names = {}  # tool_use id → tool name, to recognise subagent reports among results
    for r in records(path, window):
        t = r.get("type")
        if t == "user":
            c = r["message"].get("content")
            if is_human_prompt(r):
                out.append(f"\n{h} 👤 User  ({fmt(r.get('timestamp'))})\n\n{text_of(c).strip()}\n")
            elif a.results and isinstance(c, list):
                for b in c:
                    if b.get("type") == "tool_result":
                        body = text_of(b.get("content"))
                        name = tool_names.get(b.get("tool_use_id"), "tool")
                        # subagent reports are conclusions and stay whole; other output is cut at --max-result
                        if name not in SUBAGENT_TOOLS and len(body) > a.max_result:
                            body = body[: a.max_result] + f"\n… [{len(body) - a.max_result} chars truncated]"
                        err = " ❌" if b.get("is_error") else ""
                        out.append(f"\n<details><summary>{name} result{err}</summary>\n\n```\n{body}\n```\n</details>\n")
        elif t == "assistant":
            for b in r["message"].get("content", []):
                if b.get("type") == "tool_use":
                    tool_names[b.get("id")] = b.get("name")
                bt = b.get("type")
                if bt == "text" and b["text"].strip():
                    out.append(f"\n{h} 🤖 Assistant\n\n{b['text'].strip()}\n")
                elif bt == "thinking" and a.thinking and b.get("thinking", "").strip():
                    out.append(f"\n> 💭 {short(b['thinking'], 2000)}\n")
                elif bt == "tool_use" and (a.tools or a.results):
                    out.append(f"\n- 🔧 {render_tool_input(b['name'], b.get('input', {}))}")
    if a.subagents:
        sub_dir = os.path.join(os.path.splitext(path)[0], "subagents")
        for sp in sorted(glob.glob(os.path.join(sub_dir, "*.jsonl"))):
            out.append(f"\n{h} 🧩 Subagent `{os.path.basename(sp)}`\n")
            render(sp, a, out, window, depth + 1)


def to_markdown(path, s, a, window=(None, None), with_count=False):
    """Session header + rendered body; with_count=True also returns how many body parts were rendered."""
    since, until = window
    clip = ""
    if since or until:
        lo = fmt(since, DAY_FMT) if since else "start"
        hi = fmt(until, DAY_FMT) if until else "end"
        clip = f"\n- clipped to: {lo} → {hi} (records outside this window are omitted)"
    out = [f"# {title_of(s, 60)}\n",
           f"- session: `{os.path.splitext(os.path.basename(path))[0]}`\n- project: `{project_of(path)}`\n"
           f"- time: {fmt(s['start'], DAY_FMT)} → {fmt(s['end'], DAY_FMT)}{clip}\n"]
    header_parts = len(out)
    render(path, a, out, window)
    md = "\n".join(out) + "\n"
    return (md, len(out) - header_parts) if with_count else md


# ---------- commands ----------

def cmd_list(a):
    if not os.path.isdir(ROOT):
        sys.exit(f"No transcripts dir at {ROOT}")
    print(f"{'id':<8}  {'start':<20}  {'end':<20}  {'prompts':>7}  {'project':<30}  title")
    for i, (f, s) in enumerate(sessions_in_range(a)):
        if a.n and i >= a.n:
            break
        print(f"{sid(f)}  {fmt(s['start'], DAY_FMT):<20}  {fmt(s['end'], DAY_FMT):<20}  {s['prompts']:>7}  "
              f"{project_of(f)[:30]:<30}  {title_of(s, 70)}")


def cmd_show(a):
    path = resolve(a.session)
    md = to_markdown(path, summary(path), a)
    if a.o:
        with open(a.o, "w", encoding="utf-8") as f:
            f.write(md)
        print(f"Wrote {a.o} ({len(md)} chars)")
    else:
        print(md)


def cmd_export(a):
    os.makedirs(a.outdir, exist_ok=True)
    window = (None, None) if a.whole else a.window
    rng = f" {a.since or ''} → {a.until or 'now'}" if a.since or a.until else ""
    index = [f"# Sessions{rng}\n", "| start | end | prompts | project | title | file |", "|---|---|---|---|---|---|"]
    sessions = []
    for f, s in sorted(sessions_in_range(a), key=lambda x: x[1]["start"]):
        md, rendered = to_markdown(f, s, a, window, with_count=True)
        if not rendered:  # span overlaps the range but nothing inside it renders
            continue
        sessions.append((f, s))
        name = f"{fmt(s['start'], '%Y-%m-%d')}_{sid(f)}.md"
        with open(os.path.join(a.outdir, name), "w", encoding="utf-8") as fh:
            fh.write(md)
        title = title_of(s, 60).replace("|", "\\|")
        index.append(f"| {fmt(s['start'], DAY_FMT)} | {fmt(s['end'], DAY_FMT)} | {s['prompts']} | "
                     f"{project_of(f)} | {title} | [{name}]({name}) |")
    with open(os.path.join(a.outdir, "INDEX.md"), "w", encoding="utf-8") as fh:
        fh.write("\n".join(index) + "\n")
    if not sessions:
        print("No sessions in that range (check --since/--until/--project)", file=sys.stderr)
    print(f"Exported {len(sessions)} sessions to {a.outdir} (see INDEX.md)")


class Stats:
    """Usage totals accumulated over one or more transcripts."""

    def __init__(self):
        self.tools, self.models, self.usage, self.per_day = (collections.Counter() for _ in range(4))
        self.msg_ids = set()
        self.errors = self.prompts = self.sessions = 0

    def add(self, path, window=(None, None)):
        msgs_before, prompts_before = len(self.msg_ids), self.prompts
        for r in records(path, window):
            for name, _ in tool_uses(r):
                self.tools[name] += 1
            if r.get("type") == "assistant":
                m = r["message"]
                if m.get("id") in self.msg_ids:  # one API message is split across several records
                    continue
                self.msg_ids.add(m.get("id"))
                self.models[m.get("model", "?")] += 1
                self.per_day[fmt(r.get("timestamp"), "%Y-%m-%d")] += 1
                for k, v in (m.get("usage") or {}).items():
                    if isinstance(v, int):
                        self.usage[k] += v
            elif r.get("type") == "user":
                self.prompts += is_human_prompt(r)
                if isinstance(r["message"].get("content"), list):
                    self.errors += sum(1 for b in r["message"]["content"] if b.get("is_error"))
        self.sessions += len(self.msg_ids) > msgs_before or self.prompts > prompts_before


def cmd_stats(a):
    st = Stats()
    if a.session:
        path = resolve(a.session)
        s = summary(path)
        st.add(path, a.window)
        dur = "?"
        if s["start"] and s["end"]:
            secs = (parse_ts(s["end"]) - parse_ts(s["start"])).total_seconds()
            dur = f"{int(secs // 3600)}h{int(secs % 3600 // 60):02d}m"
        print(f"Title:     {s['title']}\nFile:      {path}\nTime:      {fmt(s['start'])} → {fmt(s['end'])} ({dur})")
        if a.since or a.until:
            print(f"Counting:  only {a.since or 'beginning'} → {a.until or 'now'}")
    elif not (a.since or a.until or a.project):
        sys.exit("stats: give a SESSION, or --since/--until/--project to aggregate a range")
    else:  # only records inside the window count; main transcripts only, no subagents
        for f, _ in sessions_in_range(a):
            st.add(f, a.window)
        print(f"Range:     {a.since or 'beginning'} → {a.until or 'now'}   active sessions: {st.sessions}")
        print("API msgs/day: " + ", ".join(f"{d}:{c}" for d, c in sorted(st.per_day.items())))
    print(f"Prompts:   {st.prompts}   API msgs: {len(st.msg_ids)}   tool errors: {st.errors}")
    print("Models:    " + ", ".join(f"{k}×{v}" for k, v in st.models.most_common()))
    print("Tokens:    " + ", ".join(f"{k}={v:,}" for k, v in st.usage.items()))
    print(f"Total tokens: {sum(st.usage.values()):,}   (excluding cache reads: "
          f"{sum(v for k, v in st.usage.items() if k != 'cache_read_input_tokens'):,})")
    print("Tool calls: " + ", ".join(f"{k}×{v}" for k, v in st.tools.most_common()))


def cmd_search(a):
    try:
        rx = re.compile(a.pattern, re.I)
    except re.error as e:
        sys.exit(f"Bad regex {a.pattern!r}: {e}")
    hits = 0
    for f, r in in_range_records(a):
        if not (r.get("type") == "assistant" or is_human_prompt(r)):
            continue
        txt = text_of(r["message"].get("content"))
        m = rx.search(txt)
        if m:
            ctx = txt[max(0, m.start() - 60): m.end() + 60]
            print(f"{sid(f)}  {fmt(r.get('timestamp'))}  {r['type']:<9} {short(ctx, 140)}")
            hits += 1
            if a.n and hits >= a.n:
                break
    print(f"-- {hits} matches" + (" (limit reached)" if a.n and hits >= a.n else ""), file=sys.stderr)


def cmd_prompts(a):
    """Every typed prompt in the range, oldest first: time, session, text."""
    rows = [(r.get("timestamp"), f, text_of(r["message"]["content"]))
            for f, r in in_range_records(a) if is_human_prompt(r)]
    for ts, f, txt in sorted(rows, key=lambda x: x[0] or ""):
        print(f"{fmt(ts, DAY_FMT)}  {sid(f)}  {short(txt, a.width)}")
    print(f"-- {len(rows)} prompts", file=sys.stderr)


def print_counted(counter, where, limit=None, prefix="", indent=""):
    """'<count>×  <key>  [session ids]' lines, most frequent first."""
    for k, v in counter.most_common(limit):
        ids = f"   [{', '.join(sorted(where[k]))}]" if where is not None else ""
        print(f"{indent}{v:>4}×  {prefix}{k}{ids}")


def cmd_files(a):
    """Files changed by Edit/Write-type tools in the range, most-edited first, with the sessions that touched them."""
    edits, where = collections.Counter(), collections.defaultdict(set)
    for f, r in in_range_records(a):
        for name, inp in tool_uses(r):
            fp = inp.get("file_path") or inp.get("notebook_path")
            if name in EDIT_TOOLS and fp:
                fp = fp.replace("\\", "/")
                edits[fp] += 1
                where[fp].add(sid(f))
    print_counted(edits, where, a.n or None)
    print(f"-- {len(edits)} files (Bash edits like sed/mv are not detected)", file=sys.stderr)


def cmd_skills(a):
    """Skill tool invocations and typed slash commands in the range."""
    skills, cmds, where = collections.Counter(), collections.Counter(), collections.defaultdict(set)
    for f, r in in_range_records(a):
        for name, inp in tool_uses(r):
            if name == "Skill":
                skills[inp.get("skill", "?")] += 1
                where[inp.get("skill", "?")].add(sid(f))
        if r.get("type") == "user":
            for m in re.findall(r"<command-name>/?([^<]+)</command-name>", text_of(r["message"].get("content"))):
                cmds[m.strip()] += 1
    print("Skill tool calls (auto-triggered or via /name):")
    print_counted(skills, where, indent="  ")
    print("Typed slash commands (includes built-ins like /clear, /model):")
    print_counted(cmds, None, prefix="/", indent="  ")


def cmd_batches(a):
    """Pack exported session .md files into reading batches of <= --budget chars (first-fit decreasing).
    Files bigger than the budget are split into line ranges, one batch each."""
    index = os.path.join(a.dir, "INDEX.md")
    if os.path.isfile(index):  # only this export's files, not leftovers from an earlier run
        with open(index, encoding="utf-8") as fh:
            files = [os.path.join(a.dir, n) for n in re.findall(r"\]\(([^)]+\.md)\)", fh.read())]
    else:
        files = sorted(glob.glob(os.path.join(a.dir, "*.md")))
    if not files:
        sys.exit(f"No session .md files in {a.dir}; run `export {a.dir} ...` first")
    pieces = []  # (chars, path, first_line, last_line)
    for f in files:
        with open(f, encoding="utf-8") as fh:
            lines = fh.read().splitlines()
        start, acc = 0, 0
        for i, line in enumerate(lines):
            if acc and acc + len(line) + 1 > a.budget:
                pieces.append((acc, f, start + 1, i))
                start, acc = i, 0
            acc += len(line) + 1
        pieces.append((acc, f, start + 1, len(lines)))
    bins = []  # [chars, [pieces]]
    for p in sorted(pieces, key=lambda x: -x[0]):
        target = next((b for b in bins if b[0] + p[0] <= a.budget), None)
        if target:
            target[0] += p[0]
            target[1].append(p)
        else:
            bins.append([p[0], [p]])
    out = []
    for i, (size, ps) in enumerate(bins, 1):
        items = [{"file": os.path.abspath(f).replace("\\", "/"), "lines": [s, e], "chars": c}
                 for c, f, s, e in sorted(ps, key=lambda x: (x[1], x[2]))]
        out.append({"batch": i, "chars": size, "items": items})
        print(f"batch {i:>2}  {size:>8,} chars  " + ", ".join(
            f"{os.path.basename(it['file'])}:{it['lines'][0]}-{it['lines'][1]}" for it in items))
    with open(os.path.join(a.dir, "batches.json"), "w", encoding="utf-8") as fh:
        json.dump(out, fh, ensure_ascii=False, indent=1)
    print(f"-- {len(files)} sessions → {len(bins)} batches (budget {a.budget:,} chars); wrote batches.json", file=sys.stderr)


PROMPT_HEADING = "## 👤 User"  # typed-prompt heading of the main transcript (subagent turns use ###)


def cmd_coverage(a):
    """Check that each digest's '## Prompt log' cites the heading line of every typed prompt in its raw range.
    Exit 1 listing the missing lines, so a reader can be re-dispatched to fill them."""
    raw_dir, dig_dir = os.path.join(a.dir, "raw"), os.path.join(a.dir, "digests")
    with open(os.path.join(raw_dir, "batches.json"), encoding="utf-8") as fh:
        parts = [it for b in json.load(fh) for it in b["items"]]
    wanted = set(a.digest or [])
    problems = checked = 0
    for it in parts:
        i = sid(os.path.basename(it["file"]).split("_", 1)[1])
        first, last = it["lines"]
        cands = [os.path.join(dig_dir, f"{i}.md"), os.path.join(dig_dir, f"{i}-L{first}.md")]
        digest = next((c for c in cands if os.path.isfile(c)), None)
        if wanted and not (digest and os.path.abspath(digest) in {os.path.abspath(w) for w in wanted}):
            continue
        checked += 1
        with open(it["file"], encoding="utf-8") as fh:
            raw = fh.read().splitlines()
        prompts = [n for n in range(first, last + 1) if raw[n - 1].startswith(PROMPT_HEADING)]
        if not digest:
            problems += 1
            print(f"MISSING DIGEST  {i} lines {first}-{last}  ({len(prompts)} prompts)  expected {cands[0]} or {cands[1]}")
            continue
        with open(digest, encoding="utf-8") as fh:
            text = fh.read()
        m = re.search(r"^## Prompt log\s*$(.*?)(?=^## |\Z)", text, re.M | re.S)
        cited = {int(n) for n in re.findall(r"\(L(\d+)\)", m.group(1))} if m else set()
        missing = [n for n in prompts if n not in cited]
        if not m and prompts:
            problems += 1
            print(f"NO PROMPT LOG   {digest}  ({len(prompts)} prompts expected)")
        elif missing:
            problems += 1
            print(f"INCOMPLETE      {digest}  {len(prompts) - len(missing)}/{len(prompts)} prompts; "
                  f"missing: " + ", ".join(f"L{n}" for n in missing))
        else:
            print(f"ok              {digest}  {len(prompts)}/{len(prompts)} prompts")
    print(f"-- {checked} parts checked, {problems} with problems", file=sys.stderr)
    sys.exit(1 if problems else 0)


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sp = p.add_subparsers(dest="cmd", required=True)

    def cmd(name, fn, help=None):
        x = sp.add_parser(name, help=help)
        x.set_defaults(fn=fn)
        return x

    def rng(x):
        x.add_argument("--project", help="project dir substring")
        x.add_argument("--since", help="YYYY-MM-DD[ HH:MM] or 7d / 12h")
        x.add_argument("--until", help="YYYY-MM-DD[ HH:MM] (date = inclusive whole day)")
        x.add_argument("--min-prompts", type=int, default=0, help="skip sessions with fewer typed prompts")
        x.add_argument("--include-sdk", action="store_true",
                       help="include non-interactive `claude -p` / SDK sessions (hidden by default)")
        x.add_argument("--include-current", action="store_true",
                       help="include the running session (hidden by default)")

    def render_opts(x):
        x.add_argument("--tools", action="store_true", help="include tool calls")
        x.add_argument("--results", action="store_true", help="include tool calls and results")
        x.add_argument("--thinking", action="store_true")
        x.add_argument("--subagents", action="store_true")
        x.add_argument("--max-result", type=int, default=1500)

    x = cmd("list", cmd_list); rng(x); x.add_argument("-n", type=int, default=20, help="0 = no limit")
    x = cmd("show", cmd_show); x.add_argument("session"); render_opts(x)
    x.add_argument("-o", help="write Markdown to file")
    x = cmd("export", cmd_export, "sessions in a date range as Markdown files + INDEX.md")
    rng(x); render_opts(x); x.add_argument("outdir")
    x.add_argument("--whole", action="store_true", help="export whole sessions, not only the part inside the range")
    x = cmd("stats", cmd_stats); x.add_argument("session", nargs="?", help="omit to aggregate over a range"); rng(x)
    x = cmd("search", cmd_search); x.add_argument("pattern"); rng(x); x.add_argument("-n", type=int, default=30, help="0 = no limit")
    x = cmd("prompts", cmd_prompts, "typed user prompts in the range, oldest first"); rng(x)
    x.add_argument("--width", type=int, default=160, help="max chars per prompt")
    x = cmd("files", cmd_files, "files changed by Edit/Write in the range"); rng(x)
    x.add_argument("-n", type=int, default=50, help="0 = no limit")
    x = cmd("skills", cmd_skills, "skill invocations and slash commands in the range"); rng(x)
    x = cmd("batches", cmd_batches, "group exported .md files into reading batches")
    x.add_argument("dir")
    # 100k chars ≈ 35–100k tokens (CJK ≈ 1 token/char), sized so one reader subagent can digest a batch in detail
    x.add_argument("--budget", type=int, default=100000, help="max chars per batch")
    x = cmd("coverage", cmd_coverage, "verify digests cite every typed prompt of their raw range")
    x.add_argument("dir", help="work dir W containing raw/ and digests/")
    x.add_argument("--digest", nargs="*", help="check only these digest files")
    a = p.parse_args()
    if hasattr(a, "since"):
        a.window = (parse_date(a.since), parse_date(a.until, end=True))
    a.fn(a)


if __name__ == "__main__":
    main()
