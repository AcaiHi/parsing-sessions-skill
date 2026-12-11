---
name: parsing-sessions
description: 跨引擎剖析 Claude Code 與 Antigravity 的對話歷程、原始記錄與封存 ZIP 檔。提供 scan、dump、grep 三大極簡 Unix 原語，支援引擎與專案篩選、串流抽取人類提示 (--user-only)、工具動作與精簡參數 (--tools-only --with-args)、報錯排查 (--errors-only) 與原生區間切片 (--tail / --from / --to / --max-chars)。當使用者提到「看過去的 session」「分析對話」「查當初為什麼改」「週報草稿」「做夢系統數據抽取」「parse-session」時載入。
---

# Parsing Sessions (Unix Core)

採用 Unix 哲學設計：**「Do one thing and do it well」**。核心以原生 Go 編譯（零外部依賴、毫秒級啟動），負責純粹的資料解構與管道；進階應用解耦至 `examples/` 任務食譜。

## 執行檔位置（勿用相對路徑 `bin/parse-session.exe`）

代理人的工作目錄通常位於專案根目錄而非本技能目錄，請一律使用完整路徑呼叫：
- **PowerShell (Windows)**：`$EXE = "$HOME\.agents-hub\skills\parsing-sessions\bin\parse-session.exe"`（若未安裝 `.agents-hub`，改用 `"$HOME\.claude\skills\parsing-sessions\bin\parse-session.exe"`）
- **Bash / macOS / Linux**：`EXE="$HOME/.claude/skills/parsing-sessions/bin/parse-session.exe"`（Unix 環境為 `parse-session`）

若本機尚無編譯檔，於本技能 `src/` 目錄執行 `go build -o ../bin/parse-session.exe .`（Unix 為 `../bin/parse-session`）。

---

## 三大核心原語 (Core Primitives)

所有子命令皆支援將旗標放在位置參數的前方或後方。

### 1. `scan`（找得到）
列出 Claude Code、Antigravity 與 ZIP 封存包的對話清單，依**最後活躍時間 (`end`)** 由新到舊排序；預設排除 `message_count == 0` 的 Antigravity 子代理空殼。

```powershell
# 列出最近 20 個對話（未指定 --since 時預設 --limit 20）
& $EXE scan

# 篩選過去 14 天所有 Antigravity 對話（指定 --since 且未給 --limit 時不截斷）
& $EXE scan --since 14d --engine antigravity

# 只看特定專案並輸出 NDJSON 供程式消費
& $EXE scan --since 30d --project my-app --json

# 納入 Antigravity 內部子代理（message_count == 0）
& $EXE scan --since 7d --include-subagents

# 掃描指定 ZIP 封存檔
& $EXE scan --zip path/to/archive.zip
```

**常用旗標**：`--since <YYYY-MM-DD|7d|24h>`、`--limit <N>`（`0` 不限；給 `--since` 時預設不限）、`--engine <claude|antigravity|agy|zip>`、`--project <substr>`、`--include-subagents`、`--zip <path>`、`--json`。

**輸出欄位對照**：
- 表格表頭：`SID`、`ENGINE`、`START`、`DURATION`、`MSGS`、`FILES`、`TITLE`
- `--json` 真實鍵名：`id`、`engine`、`start`、`end`、`duration`、`message_count`、`files_changed`、`title`、`path`

---

### 2. `dump`（抽得出乾淨結構）
串流讀取指定對話（支援 8 碼短 ID、完整 UUID、實體檔案路徑或 `archive.zip:entry`），自動過濾思考過程與系統注入標籤，輸出標準化 NDJSON。

```powershell
# 只要人類輸入，並直接取最後 15 條（不需另外 pipe python/tail）
& $EXE dump <SESSION_ID> --user-only --tail 15

# 只看特定步驟區間，並限制每則內文字數
& $EXE dump <SESSION_ID> --from 460 --to 510 --max-chars 300

# 只要工具動作、改動檔案與精簡工具參數（路徑／指令）
& $EXE dump <SESSION_ID> --tools-only --with-args

# 只要報錯與失敗記錄
& $EXE dump <SESSION_ID> --errors-only

# 抽取 ZIP 內的特定 session
& $EXE dump "path/to/archive.zip:<ENTRY_PATH>" --user-only
```

**常用旗標**：`--user-only`、`--tools-only`、`--errors-only`、`--with-args`、`--tail <N>`、`--from <idx>`、`--to <idx>`、`--max-chars <N>`。

**輸出 JSON 鍵名**：`index`、`timestamp`、`role`（`user`/`assistant`/`tool`/`error`）、`content`、`tools`、`tool_args`（加 `--with-args` 時出現）、`files`、`is_error`、`error_msg`。

---

### 3. `grep`（搜得到）
以不分大小寫正則搜尋對話紀錄（相容 `-i`），預設排除 Claude 系統噪音行（`skill_listing`、`api-request-blob`、`queue-operation`），回傳以匹配關鍵字為中心截取的合法 UTF-8 `snippet` 與標準化 8 碼 `session_id`。

```powershell
# 在特定 session 內搜尋（旗標放關鍵字前後皆可）
& $EXE grep "目標關鍵字" --session <SESSION_ID>

# 全域搜尋過去 30 天所有對話（給 --since 時預設不限筆數）
& $EXE grep "目標關鍵字" --since 30d

# 在 ZIP 封存檔中搜尋
& $EXE grep "pattern" --zip path/to/archive.zip

# 需要連系統噪音行一起搜時
& $EXE grep "pattern" --session <SESSION_ID> --include-system
```

**常用旗標**：`--session <SESSION_OR_PATH>`、`--zip <path>`、`--since <date|7d|24h>`、`--limit <N>`（預設每引擎 50；有 `--since` 時預設不限）、`--include-system`、`-i`。

**輸出 JSON 鍵名**：`session_id`、`step_index`、`timestamp`、`role`、`snippet`。

---

## 任務食譜 (Recipes & Progressive Disclosure)

進階場景與提示詞範本已模組化拆分，直接單層參閱：
- **[examples/live-context-rescue.md](examples/live-context-rescue.md)**：對話過長 / 爆 Token 時提取關鍵轉折重新開局。
- **[examples/live-in-flight-refine.md](examples/live-in-flight-refine.md)**：執行中階段性對齊，審視近期 15 步指令是否跑偏。
- **[examples/live-error-triage.md](examples/live-error-triage.md)**：集中診斷，抽取失敗與報錯記錄進行排查。
- **[examples/retro-find-evidence.md](examples/retro-find-evidence.md)**：決策追查，追蹤特定代碼或設計在歷史對話中的原因。
- **[examples/report-weekly-brief.md](examples/report-weekly-brief.md)**：成果自動化，彙整過去一週的工作軌跡與產出草稿。
- **[examples/system-auto-rsi.md](examples/system-auto-rsi.md)**：記憶演化，為做夢系統 (Dreaming) 提供非同步數據流。
