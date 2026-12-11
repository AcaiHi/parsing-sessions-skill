# 記憶演化：為做夢系統 (Dreaming) 提供非同步數據流

## 何時使用
在夜間、非同步或排程做夢系統中，提煉長期工作習慣、踩坑經驗與使用者偏好。

## 管道指令 (Pipeline)

```powershell
# 掃描今天所有非子代理對話（JSONL 格式）
& $EXE scan --since 24h --json

# 抽取今天的人類指令與報錯經驗
& $EXE dump <SESSION_ID> --user-only --max-chars 500
& $EXE dump <SESSION_ID> --errors-only
```

## 代理人提示詞食譜 (Prompt Recipe)

```text
你現在是做夢反省模組 (Dreaming Engine)。請閱讀以下今天的互動歷程：
1. 提取使用者的工作習慣（如偏好的語言、格式、溝通方式、討厭的冗言）。
2. 提取今天踩過的坑（工具失敗原因、路徑問題）並沉澱為長期防禦規則。
3. 將產出整理為標準的 memory / rules 條目格式。
```
