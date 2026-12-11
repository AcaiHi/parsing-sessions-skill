package engines

import (
	"bufio"
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"parsing-sessions/model"
)

// 依 Claude Code 實際 transcript 格式手寫的片段：
// 字串型與陣列型錯誤內容、成功結果、找不到對應 tool_use 的錯誤、
// 以及會重複出現同一筆錯誤的 api-request-blob 行。
const claudeErrorFixture = `{"type":"user","timestamp":"2026-11-03T07:00:00.000Z","message":{"role":"user","content":"幫我看一下 build"}}
{"type":"assistant","timestamp":"2026-11-03T07:00:01.000Z","message":{"role":"assistant","content":[{"type":"text","text":"先跑一下"},{"type":"tool_use","id":"toolu_A","name":"Bash","input":{"command":"go build"}}]}}
{"type":"user","timestamp":"2026-11-03T07:00:02.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_A","is_error":true,"content":"exit status 1: undefined: foo"}]}}
{"type":"assistant","timestamp":"2026-11-03T07:00:03.000Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_B","name":"Read","input":{"file_path":"a.go"}},{"type":"tool_use","id":"toolu_C","name":"Edit","input":{"file_path":"b.go"}}]}}
{"type":"user","timestamp":"2026-11-03T07:00:04.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_B","content":"package main"},{"type":"tool_result","tool_use_id":"toolu_C","is_error":true,"content":[{"type":"text","text":"String to replace not found"},{"type":"text","text":"in b.go"}]}]}}
{"type":"api-request-blob","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_A","is_error":true,"content":"exit status 1: undefined: foo"}]}}
{"type":"user","timestamp":"2026-11-03T07:00:05.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_missing","is_error":true,"content":"not found"}]}}
`

func dumpTurns(t *testing.T, input string, userOnly, toolsOnly, errorsOnly bool) []model.Turn {
	t.Helper()
	var buf bytes.Buffer
	if err := DumpClaudeStream(strings.NewReader(input), userOnly, toolsOnly, errorsOnly, &buf); err != nil {
		t.Fatalf("DumpClaudeStream: %v", err)
	}
	var turns []model.Turn
	sc := bufio.NewScanner(&buf)
	for sc.Scan() {
		var tr model.Turn
		if err := json.Unmarshal(sc.Bytes(), &tr); err != nil {
			t.Fatalf("輸出不是合法 NDJSON: %v: %s", err, sc.Text())
		}
		turns = append(turns, tr)
	}
	return turns
}

// TestDumpClaudeErrorsOnly 檢查 --errors-only 的筆數、時間戳、工具名稱與錯誤文字
func TestDumpClaudeErrorsOnly(t *testing.T) {
	turns := dumpTurns(t, claudeErrorFixture, false, false, true)

	want := []struct {
		ts, tool, msg string
	}{
		{"2026-11-03T07:00:02.000Z", "Bash", "exit status 1: undefined: foo"},
		{"2026-11-03T07:00:04.000Z", "Edit", "String to replace not found\nin b.go"},
		{"2026-11-03T07:00:05.000Z", "", "not found"},
	}
	if len(turns) != len(want) {
		t.Fatalf("錯誤筆數 = %d，預期 %d（api-request-blob 不應重複計入）: %+v", len(turns), len(want), turns)
	}
	for i, w := range want {
		got := turns[i]
		if got.Role != "error" || !got.IsError {
			t.Errorf("[%d] role/is_error = %q/%v", i, got.Role, got.IsError)
		}
		if got.Timestamp != w.ts {
			t.Errorf("[%d] timestamp = %q，預期 %q", i, got.Timestamp, w.ts)
		}
		gotTool := ""
		if len(got.Tools) > 0 {
			gotTool = got.Tools[0]
		}
		if gotTool != w.tool {
			t.Errorf("[%d] tool = %q，預期 %q", i, gotTool, w.tool)
		}
		if got.ErrorMsg != w.msg {
			t.Errorf("[%d] error_msg = %q，預期 %q", i, got.ErrorMsg, w.msg)
		}
	}
}

// TestDumpClaudeErrorMsgTruncatedByRune 檢查長錯誤文字以字元截斷且維持合法 UTF-8
func TestDumpClaudeErrorMsgTruncatedByRune(t *testing.T) {
	long := strings.Repeat("錯", errorSnippetRunes+50)
	input := `{"type":"assistant","timestamp":"t0","message":{"content":[{"type":"tool_use","id":"x","name":"Bash","input":{}}]}}
{"type":"user","timestamp":"t1","message":{"content":[{"type":"tool_result","tool_use_id":"x","is_error":true,"content":"` + long + `"}]}}
`
	turns := dumpTurns(t, input, false, false, true)
	if len(turns) != 1 {
		t.Fatalf("錯誤筆數 = %d，預期 1", len(turns))
	}
	msg := turns[0].ErrorMsg
	if !utf8.ValidString(msg) {
		t.Fatalf("截斷後不是合法 UTF-8")
	}
	if n := utf8.RuneCountInString(strings.TrimSuffix(msg, "...")); n != errorSnippetRunes {
		t.Errorf("截斷後字元數 = %d，預期 %d", n, errorSnippetRunes)
	}
}

// TestDumpClaudeOtherModesUnchanged 檢查其他模式的輸出不受錯誤抽取影響
func TestDumpClaudeOtherModesUnchanged(t *testing.T) {
	user := dumpTurns(t, claudeErrorFixture, true, false, false)
	if len(user) != 1 || user[0].Content != "幫我看一下 build" {
		t.Errorf("--user-only 輸出不符: %+v", user)
	}

	tools := dumpTurns(t, claudeErrorFixture, false, true, false)
	if len(tools) != 2 {
		t.Fatalf("--tools-only 筆數 = %d，預期 2: %+v", len(tools), tools)
	}
	for _, tr := range tools {
		if tr.Role == "error" {
			t.Errorf("--tools-only 不應輸出錯誤列: %+v", tr)
		}
	}

	all := dumpTurns(t, claudeErrorFixture, false, false, false)
	for _, tr := range all {
		if tr.Role == "error" {
			t.Errorf("預設 dump 不應輸出錯誤列: %+v", tr)
		}
	}
	if len(all) != 3 {
		t.Errorf("預設 dump 筆數 = %d，預期 3: %+v", len(all), all)
	}
}
