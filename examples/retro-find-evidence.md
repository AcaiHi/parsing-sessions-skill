# 決策追查：追蹤特定程式碼或決策在歷史對話中的原因

## 何時使用
需要知道「某個常數、某個函式或架構設計當初是為了解決什麼問題而寫」時。

## 管道指令 (Pipeline)

```powershell
# 搜尋過去 30 天所有對話，取得 8 碼 session_id 與以關鍵字為中心的 snippet
& $EXE grep "<KEYWORD>" --since 30d

# 只抽取該 session 目標步驟前後區間（避免整份印出）
& $EXE dump <TARGET_SID> --from <START_IDX> --to <END_IDX> --max-chars 400
```

## 代理人提示詞食譜 (Prompt Recipe)

```text
請根據以下檢索到的對話紀錄片段，還原當初這項決策的因果：
1. 使用者是在遇到什麼具體情境下提出這個需求的？
2. 當時代理人嘗試了哪些方案，最後選擇目前做法的依據是什麼？
```
