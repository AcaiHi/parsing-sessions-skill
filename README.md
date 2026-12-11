# parsing-sessions：跨引擎極簡對話剖析工具（Go Unix Core）

`parsing-sessions` 是一個採用 Unix 哲學設計的 Agent Skill 與原生 Go CLI 工具（`parse-session`），可跨引擎讀取 **Claude Code**（`~/.claude/projects/`）、**Antigravity**（`~/.gemini/antigravity*/brain/`）與 **ZIP 封存包** 的對話紀錄，提供 `scan`、`dump`、`grep` 三大極簡原語。

## 核心設計原則

- **零外部依賴、毫秒級啟動**：原生 Go 編譯單一執行檔，無需 Python 環境或額外相依套件。
- **乾淨結構化串流**：自動過濾模型思考過程與系統注入噪音（`skill_listing`、`api-request-blob`、`queue-operation`、`<system-reminder>`、`<agent-message>` 等），以 NDJSON 輸出供管線與代理直接消費。
- **原生切片免繞路**：內建 `--engine`、`--project`、`--tail`、`--from`/`--to`、`--max-chars`、`--with-args`，不需要每次再 pipe `jq` 或寫臨時 Python 腳本。
- **任務食譜解耦**：所有高階場景（週報草稿、決策考古、爆上下文自救、錯誤診斷、做夢系統資料流）集中在 `examples/` 目錄，按需載入。

## 快速建置與安裝

```bash
# 1. 下載至技能目錄（Claude Code 或共享 agents-hub）
git clone git@github.com:AcaiHi/parsing-sessions-skill.git ~/.claude/skills/parsing-sessions

# 2. 編譯原生執行檔（Windows 輸出 .exe，macOS / Linux 省略副檔名）
cd ~/.claude/skills/parsing-sessions/src
go build -o ../bin/parse-session.exe .
```

## 三大核心指令

```bash
# 1. scan：依最後活躍時間列出對話（預設排除 MSGS=0 的子代理空殼）
parse-session scan --since 14d --engine antigravity --json
parse-session scan --since 30d --project my-app

# 2. dump：抽取乾淨 NDJSON，支援原生切片與精簡參數
parse-session dump <SESSION_ID> --user-only --tail 15
parse-session dump <SESSION_ID> --from 460 --to 510 --max-chars 300
parse-session dump <SESSION_ID> --tools-only --with-args
parse-session dump <SESSION_ID> --errors-only

# 3. grep：排除系統噪音並以匹配位置為中心輸出合法 UTF-8 snippet
parse-session grep "目標關鍵字" --session <SESSION_ID>
parse-session grep "目標關鍵字" --since 30d
parse-session grep "pattern" --zip path/to/archive.zip
```

完整旗標與 JSON 鍵名對照請參閱 [SKILL.md](SKILL.md)。

## 檔案結構

```text
parsing-sessions/
├── README.md        專案說明與建置指南
├── SKILL.md         給 Agent 載入的核心指令規格與 JSON Schema
├── src/             Go 原生原始碼與端對端回歸測試（go test ./...）
│   ├── main.go
│   ├── main_test.go
│   ├── model/
│   └── engines/
├── examples/        六大任務食譜（live-* / retro-* / report-* / system-*）
└── evals/           回歸測試情境與演化實測紀錄（evals.json / eval-record.json）
```

## 測試

```bash
cd src
go test -v ./...
```
