# parsing-sessions：讓 Claude 讀懂你過去的每一段對話

你每天跟 Claude Code 講了很多事：討論設計、修 bug、做決定、臨時改方向。這些內容其實都存在電腦裡（`~/.claude/projects/` 底下的 `.jsonl` 檔），只是散落在幾十個 session 裡，平常根本不會回頭翻。

這個 skill 做的事很單純：**請 Claude 幫你把這些對話讀完、整理好**。你可以拿來寫週報、做簡報、找回「上次那個結論到底是什麼」，或是看看這週到底花了多少 token。

**目錄**：[它能幫你做什麼](#它能幫你做什麼) · [它怎麼運作](#它怎麼運作為什麼不會漏掉細節) · [兩個最常用的時機](#兩個最常用的時機) · [下提示的小技巧](#下提示的小技巧) · [時間和成本](#要花多少時間和成本) · [自己跑 script](#進階自己跑-script) · [常見問題](#常見問題) · [檔案結構](#檔案結構) · [安裝](#安裝)

---

## 它能幫你做什麼

| 你想做的事 | 直接這樣跟 Claude 說 |
|---|---|
| 做週報、週報簡報 | 「我要做這禮拜的週報 html slide」 |
| 回顧一段時間做了什麼 | 「上週我做了哪些事？幫我整理」 |
| 找回某次討論的結論 | 「上次我們討論 candidate list 的結論是什麼？」 |
| 看用量 | 「這個月用了多少 token？哪個工具用最多？」 |
| 找改過的檔案 | 「上週改了哪些檔案？」「Workbench.tsx 是哪次對話改的？」 |
| 檢查 skill 有沒有在用 | 「上週用了哪些 skill？有哪些裝了卻沒用過？」 |
| 備份或分享對話 | 「把 9 月跟 aco-nsp 有關的對話匯出成 markdown」 |
| 接續之前的工作 | 「afb612a9 那次做到哪裡了？下一步是什麼？」 |

不用記任何指令，用平常講話的方式問就好。Claude 會自己判斷要用這個 skill。

---

## 它怎麼運作（為什麼不會漏掉細節）

最常見的用法是「先完整讀過一段時間的對話，再拿去做東西」，例如做週報簡報。這時候資料量可能很大（忙的一週可能有幾 MB 的對話），如果讓一個 agent 全部塞進腦袋，一定會讀不完或開始跳著看。

所以這個 skill 的做法是**分工**：

```
你：「我要做這禮拜的週報 html slide」
        │
        ▼
主 agent：把「這禮拜」換成確切日期，然後只負責派工，自己不讀原始對話
        │
        ├─ ① 準備：匯出這段時間的對話，依資料量切成好幾批
        ├─ ② 讀取：每一批派一個 subagent，同時開工，每個 session 寫一份詳細摘要
        ├─ ③ 檢查：用程式確認「你打過的每一句話」都有出現在摘要裡，漏了就退回重寫
        ├─ ④ 整合：把所有摘要整理成一份總覽 brief.md
        └─ ⑤ 分段：每個專案再派一個 subagent，整理成可以直接做成投影片的內容
        │
        ▼
主 agent 讀 brief.md → 交給做簡報的 skill
```

### 它保證什麼

- **你說的每一句話都會被保留。** 每份摘要都有「提示紀錄」，原文照抄、附上行號。有一個 `coverage` 檢查會逐條比對，少一條就不會進到下一步。
- **是整理，不是過濾。** 匯出的內容包含 Claude 說了什麼、做了什麼（每個工具呼叫）、工具的輸出（每筆 300 字內），以及 subagent 的完整回報。
- **每一點都找得回原文。** brief → 摘要 → 原文，一層一層都有標記。brief 的每一點附 session id，摘要的每一點附原文行號。
- **主 agent 不會被資料淹沒。** 它只讀 5–10k 字的 brief，細節都留在檔案裡，需要時再派人去查。

### 會被排除的只有這些（都不是你的對話內容）

- hook 或腳本在背景用 `claude -p` 自動跑出來的 session（有時一天好幾百個）
- 系統自己插入的文字：背景任務通知、對話壓縮摘要、斜線指令的外殼
- 目前正在進行的這個 session

---

## 兩個最常用的時機

### 1. 做東西之前：先完整讀過

> 「我要做這禮拜的週報 html slide」
> 「幫我寫上週的回顧，要包含每個專案的進度和卡住的地方」
> 「整理 9/1 到 9/15 EvoPlayground 的所有討論，我要做成期中報告」

Claude 會先告訴你它用的日期範圍，然後跑完上面那套流程。跑完之後你會拿到：

```
<scratchpad>/sessions/<日期範圍>/
├── brief.md          總覽：每個專案、時間軸、數字、還沒做完的事、session 索引
├── sections/*.md     每個專案一份，可直接做成投影片的詳細內容
├── digests/*.md      每個 session 一份詳細摘要（含你的每一句提示原文）
├── raw/*.md          原始對話（只含這段時間的部分）
└── prompts.txt / files.txt / stats.txt / skills.txt
```

### 2. 做到一半：補細節

> 「週二那個 benchmark 的數字是多少？」
> 「我們當初為什麼決定不用 DP？」
> 「那次 Docker 打包遇到的錯誤是什麼？」

Claude 會派一個 subagent 去查對應的摘要和原文，幾秒到一分鐘內回來，而且會附上 session id 跟原文，讓你可以核對。

---

## 下提示的小技巧

- **講清楚時間範圍。** 「這禮拜」「上週」「9/15 到 9/20」都可以，Claude 會自己換算成日期，也會先跟你確認。
- **講清楚要拿來做什麼。** 「要做簡報」「要寫給老師看的進度報告」「只是我自己想回顧」，整理出來的重點和詳細程度會不一樣。
- **限定專案可以更快。** 「只看 aco-nsp」「EvoPlayground 就好」。
- **找結論時給關鍵字，中英文都給更好。** 「candidate list／候選清單」比「那個演算法的東西」好找很多。
- **想看原文就直接說。** 「把 afb612a9 那次完整給我看」「附上原文」。

---

## 要花多少時間和成本？

每個 subagent 都用 Opus（effort low）。大概的量：

| 範圍 | 參考量 | subagent 數 | 時間 |
|---|---|---|---|
| 一個安靜的週間（例：9/21–9/23，11 個 session） | 約 150–300k 字 | 4–6 個 | 約 5 分鐘 |
| 忙碌的一整週（例：9/14–9/20，53 個 session） | 約 4.6 MB | 35 批 → 約 40 個 | 10–20 分鐘 |

問單一問題（token 用量、找結論、改過的檔案）只會派 1 個 subagent，很快。

---

## 進階：自己跑 script

不透過 Claude 也可以直接用，只需要 Python 3.8 以上，沒有其他套件：

```bash
S=~/.claude/skills/parsing-sessions/scripts/parse_session.py

python $S list --since 2026-09-15 --until 2026-09-21 -n 0   # 列出這段時間的 session
python $S search "候選清單|candidate.?list"                # 搜尋關鍵字
python $S stats --since 7d                                 # 最近 7 天的用量
python $S prompts --since 2026-09-22                       # 這段時間你打過的所有提示
python $S files --since 7d                                 # 改過的檔案
python $S skills --since 7d                                # 用過的 skill
python $S show afb612a9 --tools -o out.md                  # 把一個 session 轉成 markdown
python $S export ./out --since 2026-09-01 --until 2026-09-30   # 批次匯出
```

日期可以寫 `2026-09-15`、`"2026-09-15 14:00"`，或是 `7d`、`12h` 這種相對時間。完整的指令說明在 [reference/commands.md](reference/commands.md)。

---

## 常見問題

**Q：它會不會亂改我的東西？**
不會。它只讀 `~/.claude/projects/` 裡的對話紀錄，產出的檔案都寫在暫存資料夾（或你指定的匯出資料夾）。

**Q：摘要會不會漏掉我講過的話？**
你打的每一句提示都會原文收錄，而且有程式檢查。Claude 的回答、工具輸出這類內容是「整理」，不是逐字保留，但每一點都附原文行號，隨時能追回去看。

**Q：為什麼有些 session 沒出現？**
可能是：(1) 它是背景自動跑的 `claude -p` session；(2) 它在你指定的時間範圍外；(3) 它是現在這個對話。前兩種如果真的需要，可以跟 Claude 說「包含背景自動跑的 session」。

**Q：token 數字怎麼那麼大？**
大部分是「快取讀取」（cache read），也就是重複讀同一段上下文，價格比一般輸入便宜很多。Claude 回報時會同時給「含快取」和「不含快取」兩個數字。

**Q：subagent 在做什麼，我看得到嗎？**
看得到。它們的回報會完整保留在匯出的對話裡，摘要也會整理進去。

---

## 檔案結構

```
parsing-sessions/
├── README.md                      你正在看的這份
├── SKILL.md                       給 Claude 看的操作說明（何時用、怎麼派工）
├── scripts/parse_session.py       實際讀取、匯出、檢查的程式
├── reference/
│   ├── roles.md                   每種 subagent 該做什麼、摘要與 brief 的格式
│   ├── commands.md                script 指令手冊
│   └── transcript-format.md       原始 .jsonl 的格式說明
├── agents/session-reader.md       專用 subagent 設定，安裝時複製到 ~/.claude/agents/
└── evals/evals.json               測試情境
```

---

## 安裝

```bash
git clone git@github.com:AcaiHi/parsing-sessions-skills.git ~/.claude/skills/parsing-sessions
cp ~/.claude/skills/parsing-sessions/agents/session-reader.md ~/.claude/agents/
```

裝好之後**開一個新的 Claude Code session**，skill 和 subagent 才會被載入。接著直接問「上週我做了什麼？」試試看。

> `agents/session-reader.md` 是專用 subagent 的設定（Opus、effort low）。沒有複製它也能跑，Claude 會改用 general-purpose + Opus，只是派工時要多寫一點說明。
