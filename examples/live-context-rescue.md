# 即時自救：對話過長 / 爆 Token 時提取關鍵轉折

## 何時使用
當目前對話步驟超過 300~500 步、上下文長度接近上限或代理人開始出現重複行為時，抽取關鍵需求與修改成果，乾淨重新開局。

## 管道指令 (Pipeline)

```powershell
# 抽取該 session 所有人類輸入（過濾掉系統 metadata）
& $EXE dump <SESSION_ID> --user-only --max-chars 500

# 抽取該 session 工具動作、精簡參數與修改過的檔案清單
& $EXE dump <SESSION_ID> --tools-only --with-args
```

## 代理人提示詞食譜 (Prompt Recipe)

```text
請根據以下提供的對話人類輸入清單與檔案變更，幫我整理出精簡的「交接摘要」：
1. 本對話的核心目標與最初始需求。
2. 歷程中的關鍵轉折、決策與使用者重要修正。
3. 最終改動了哪些檔案、達成了什麼進度。
4. 下一步尚未完成的事項。

[貼上 dump --user-only 的輸出]
```
