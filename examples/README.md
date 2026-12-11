# Examples 索引與場景導引 (Recipes Catalog)

本目錄存放高階任務食譜 (Recipes)，貫徹 Unix 哲學：核心只負責提取資料管道，應用透過 Prompt 與管線彈性組裝。

## 命名規範
統一採用 `<category>-<verb>-<target>.md` 語意命名：
- `live-*`：當前執行中（即時維護／自救／除錯）
- `retro-*`：歷史回顧與代碼考古（追蹤因果／檔案變更）
- `report-*`：彙整與產出（週報／交付報告／成果簡報）
- `system-*`：系統演化與記憶（做夢系統 Dreaming / Memory / 反省）

## 食譜清單
- **[live-context-rescue.md](live-context-rescue.md)**：對話過長 / 爆 Token 時提取關鍵轉折重新開局。
- **[live-in-flight-refine.md](live-in-flight-refine.md)**：執行中階段性對齊，審視近期 15 步指令是否跑偏。
- **[live-error-triage.md](live-error-triage.md)**：集中診斷，抽取失敗與報錯記錄進行排查。
- **[retro-find-evidence.md](retro-find-evidence.md)**：決策追查，追蹤特定代碼或設計在歷史對話中的原因。
- **[report-weekly-brief.md](report-weekly-brief.md)**：成果自動化，彙整過去一週的工作軌跡與產出草稿。
- **[system-auto-rsi.md](system-auto-rsi.md)**：記憶演化，為做夢系統 (Dreaming) 提供非同步數據流。
