package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"parsing-sessions/model"
)

// buildTestBinary compiles the CLI once into t.TempDir() for black-box E2E tests.
func buildTestBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "parse-session-test.exe")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build failed: %v\n%s", err, string(out))
	}
	return bin
}

// runCLI executes the compiled binary with an isolated synthetic HOME/USERPROFILE.
func runCLI(t *testing.T, bin, fakeHome string, args ...string) (string, string, error) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	env := []string{}
	for _, kv := range os.Environ() {
		upper := strings.ToUpper(kv)
		if strings.HasPrefix(upper, "USERPROFILE=") || strings.HasPrefix(upper, "HOME=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "USERPROFILE="+fakeHome, "HOME="+fakeHome)
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

// setupSyntheticHome creates isolated Claude, Antigravity, and Zip fixtures covering all real-world edge cases.
func setupSyntheticHome(t *testing.T) (homeDir, zipFile string) {
	t.Helper()
	homeDir = t.TempDir()
	now := time.Now().UTC()
	ts := func(d time.Duration) string {
		return now.Add(d).Format(time.RFC3339)
	}

	// 1. Claude project alpha: long-running session (started 5d ago, active 10m ago), Chinese title > 60 bytes,
	//    system-reminder injection, tool_use with args, skill_listing noise, api-request-blob noise, keyword deep in line.
	projAlpha := filepath.Join(homeDir, ".claude", "projects", "D--Workspace-alpha-app")
	if err := os.MkdirAll(projAlpha, 0755); err != nil {
		t.Fatal(err)
	}
	longPrefix := strings.Repeat("填充文字用於把關鍵字推到兩百位元組之後的位置，", 12)
	claudeTarget := filepath.Join(projAlpha, "aaaa1111-2222-3333-4444-555566667777.jsonl")
	claudeLines := []string{
		fmt.Sprintf(`{"type":"attachment","timestamp":%q,"attachment":{"type":"skill_listing","content":"- parsing-sessions: parse-session and 特殊關鍵字XYZ in skill list"}}`, ts(-120*time.Hour)),
		fmt.Sprintf(`{"type":"api-request-blob","timestamp":%q,"message":{"role":"system","content":"system prompt mentioning 特殊關鍵字XYZ"}}`, ts(-120*time.Hour)),
		fmt.Sprintf(`{"type":"queue-operation","timestamp":%q,"operation":"enqueue","content":"queued 特殊關鍵字XYZ"}`, ts(-120*time.Hour)),
		fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"role":"user","content":"追蹤一個非常長而且包含許多中文字符的專案開發進度與架構重構規劃測試標題是否會截斷出亂碼"}}`, ts(-120*time.Hour)),
		fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"role":"user","content":"<system-reminder>\nInternal reminder should be filtered\n</system-reminder>"}}`, ts(-119*time.Hour)),
		fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"role":"user","content":"<agent-message from=\"sub1\">subagent handback</agent-message>"}}`, ts(-118*time.Hour)),
		fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"role":"assistant","content":[{"type":"text","text":%q},{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"go test ./..."}}]}}`, ts(-2*time.Hour), longPrefix+"這裡出現了特殊關鍵字XYZ在深處上下文中"),
		fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"role":"user","content":"第二句真正的人類輸入"}}`, ts(-1*time.Hour)),
		fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"role":"assistant","content":[{"type":"tool_use","id":"t2","name":"Edit","input":{"file_path":"D:/Workspace/alpha-app/main.go"}}]}}`, ts(-30*time.Minute)),
		fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"role":"user","content":"第三句真正的人類輸入"}}`, ts(-20*time.Minute)),
		fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"role":"user","content":"第四句真正的人類輸入"}}`, ts(-10*time.Minute)),
	}
	if err := os.WriteFile(claudeTarget, []byte(strings.Join(claudeLines, "\n")+"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// 2. Claude project beta: 25 recent sessions (newer Start than aaaa1111, older End) to test --since limit and grep --session isolation.
	projBeta := filepath.Join(homeDir, ".claude", "projects", "D--Workspace-beta-tool")
	if err := os.MkdirAll(projBeta, 0755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 25; i++ {
		sid := fmt.Sprintf("bbbb%04d-0000-0000-0000-000000000000", i)
		startOffset := -time.Duration(2+i) * time.Hour
		endOffset := startOffset + 5*time.Minute
		content := fmt.Sprintf(
			`{"type":"user","timestamp":%q,"message":{"role":"user","content":"beta session %d with 特殊關鍵字XYZ"}}`+"\n"+
				`{"type":"assistant","timestamp":%q,"message":{"role":"assistant","content":[{"type":"text","text":"ok %d"}]}}`+"\n",
			ts(startOffset), i, ts(endOffset), i,
		)
		if err := os.WriteFile(filepath.Join(projBeta, sid+".jsonl"), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	// 3. Antigravity main session: quoted Path args + Chinese title > 60 bytes
	agyMainDir := filepath.Join(homeDir, ".gemini", "antigravity", "brain", "cccc1111-2222-3333-4444-555566667777", ".system_generated", "logs")
	if err := os.MkdirAll(agyMainDir, 0755); err != nil {
		t.Fatal(err)
	}
	agyMainLines := []string{
		fmt.Sprintf(`{"step_index":0,"source":"USER","type":"USER_INPUT","status":"DONE","created_at":%q,"content":"<USER_REQUEST>\n這是一個跨平台工具的中文長標題測試用來確認不會把中文字元切斷成無效字元\n</USER_REQUEST>"}`, ts(-90*time.Minute)),
		fmt.Sprintf(`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":%q,"content":"檢查檔案中","tool_calls":[{"name":"write_file","args":{"Path":"\"C:\\\\Users\\\\demo\\\\project\\\\handler.go\""}},{"name":"run_command","args":{"CommandLine":"\"go test ./...\""}}]}`, ts(-85*time.Minute)),
		fmt.Sprintf(`{"step_index":2,"source":"USER","type":"USER_INPUT","status":"DONE","created_at":%q,"content":"<USER_REQUEST>\n請再確認一次邊界條件\n</USER_REQUEST>"}`, ts(-80*time.Minute)),
	}
	if err := os.WriteFile(filepath.Join(agyMainDir, "transcript.jsonl"), []byte(strings.Join(agyMainLines, "\n")+"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// 4. Antigravity subagent shell session (SYSTEM_MESSAGE only, MSGS=0)
	agySubDir := filepath.Join(homeDir, ".gemini", "antigravity", "brain", "dddd1111-2222-3333-4444-555566667777", ".system_generated", "logs")
	if err := os.MkdirAll(agySubDir, 0755); err != nil {
		t.Fatal(err)
	}
	agySubLines := []string{
		fmt.Sprintf(`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":%q,"content":"<SYSTEM_MESSAGE>\n[Message] sender=cccc1111 content=internal worker task\n</SYSTEM_MESSAGE>"}`, ts(-5*time.Minute)),
		fmt.Sprintf(`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":%q,"content":"done worker"}`, ts(-4*time.Minute)),
	}
	if err := os.WriteFile(filepath.Join(agySubDir, "transcript.jsonl"), []byte(strings.Join(agySubLines, "\n")+"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// 5. Zip archive with one synthetic session
	zipFile = filepath.Join(t.TempDir(), "archive.zip")
	zf, err := os.Create(zipFile)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, err := zw.Create("eeee1111-2222-3333-4444-555566667777/.system_generated/logs/transcript.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	zipLine := fmt.Sprintf(`{"step_index":0,"source":"USER","type":"USER_INPUT","status":"DONE","created_at":%q,"content":"<USER_REQUEST>\n封存檔裡的中文長標題用來測試壓縮檔內部的截斷與搜尋功能是否完全正常運作以及目標詞ZIPONLYTOKEN\n</USER_REQUEST>"}`+"\n", ts(-3*time.Hour))
	if _, err := w.Write([]byte(zipLine)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zf.Close(); err != nil {
		t.Fatal(err)
	}

	return homeDir, zipFile
}

// H1: grep flags after pattern (--session, --zip, -i), noise filtering, centered valid-UTF8 snippet, normalized 8-char SID.
func TestH1_GrepFlagsNoiseAndCenteredSnippet(t *testing.T) {
	bin := buildTestBinary(t)
	home, zipFile := setupSyntheticHome(t)

	// 1. --session placed AFTER pattern must only return hits from target session and exclude system noise
	out, stderr, err := runCLI(t, bin, home, "grep", "特殊關鍵字XYZ", "--session", "aaaa1111")
	if err != nil {
		t.Fatalf("grep --session failed: %v\nstderr: %s", err, stderr)
	}
	var hits []model.GrepHit
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		var h model.GrepHit
		if err := json.Unmarshal(sc.Bytes(), &h); err != nil {
			t.Fatalf("invalid jsonl: %v: %s", err, sc.Text())
		}
		hits = append(hits, h)
	}
	if len(hits) != 1 {
		t.Fatalf("expected exactly 1 non-noise hit in aaaa1111, got %d: %+v", len(hits), hits)
	}
	if hits[0].SessionID != "aaaa1111" {
		t.Errorf("expected normalized 8-char session_id aaaa1111, got %q", hits[0].SessionID)
	}
	if !strings.Contains(hits[0].Snippet, "特殊關鍵字XYZ") {
		t.Errorf("snippet must center around match and contain keyword, got: %q", hits[0].Snippet)
	}
	if !utf8.ValidString(hits[0].Snippet) {
		t.Errorf("snippet contains invalid UTF-8: %q", hits[0].Snippet)
	}

	// 2. --include-system should surface the filtered system noise lines
	outSys, stderr, err := runCLI(t, bin, home, "grep", "特殊關鍵字XYZ", "--session", "aaaa1111", "--include-system")
	if err != nil {
		t.Fatalf("grep --include-system failed: %v\nstderr: %s", err, stderr)
	}
	sysLines := strings.Split(strings.TrimSpace(outSys), "\n")
	if len(sysLines) < 4 {
		t.Errorf("expected >=4 hits with --include-system, got %d", len(sysLines))
	}

	// 3. --zip placed AFTER pattern must search the zip file
	outZip, stderr, err := runCLI(t, bin, home, "grep", "ZIPONLYTOKEN", "--zip", zipFile)
	if err != nil {
		t.Fatalf("grep --zip after pattern failed: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(outZip, "ZIPONLYTOKEN") {
		t.Errorf("expected hit inside zip file, got: %q", outZip)
	}

	// 4. -i flag must be accepted without error
	outI, stderr, err := runCLI(t, bin, home, "grep", "-i", "ziponlytoken", "--zip", zipFile)
	if err != nil {
		t.Fatalf("grep -i failed: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(outI, "ZIPONLYTOKEN") {
		t.Errorf("expected case-insensitive hit with -i, got: %q", outI)
	}
}

// H2: scan sorts by End (last active), valid UTF-8 titles, cleans Antigravity quoted paths, filters subagents & system injections.
func TestH2_ScanSortingUTF8CleaningAndSubagents(t *testing.T) {
	bin := buildTestBinary(t)
	home, zipFile := setupSyntheticHome(t)

	// 1. Default scan: excludes MSGS=0 Antigravity subagent dddd1111, sorts by End (aaaa1111 active 10m ago must be first)
	out, stderr, err := runCLI(t, bin, home, "scan", "--since", "7d", "--json")
	if err != nil {
		t.Fatalf("scan failed: %v\nstderr: %s", err, stderr)
	}
	var metas []model.SessionMeta
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		var m model.SessionMeta
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("invalid jsonl: %v", err)
		}
		metas = append(metas, m)
	}
	if len(metas) == 0 {
		t.Fatal("expected non-empty scan results")
	}
	if metas[0].ID != "aaaa1111" {
		t.Errorf("expected most recently active session aaaa1111 first (sorted by End), got %q", metas[0].ID)
	}
	for _, m := range metas {
		if m.ID == "dddd1111" {
			t.Errorf("expected Antigravity MSGS=0 subagent dddd1111 excluded by default")
		}
		if !utf8.ValidString(m.Title) {
			t.Errorf("session %s has invalid UTF-8 title: %q", m.ID, m.Title)
		}
	}

	// 2. --include-subagents must include dddd1111
	outSub, stderr, err := runCLI(t, bin, home, "scan", "--since", "7d", "--include-subagents", "--json")
	if err != nil {
		t.Fatalf("scan --include-subagents failed: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(outSub, `"id":"dddd1111"`) {
		t.Errorf("expected dddd1111 when --include-subagents is passed")
	}

	// 3. Zip scan title must also be valid UTF-8
	outZip, stderr, err := runCLI(t, bin, home, "scan", "--zip", zipFile, "--json")
	if err != nil {
		t.Fatalf("scan --zip failed: %v\nstderr: %s", err, stderr)
	}
	scZip := bufio.NewScanner(strings.NewReader(outZip))
	for scZip.Scan() {
		var m model.SessionMeta
		if err := json.Unmarshal(scZip.Bytes(), &m); err == nil {
			if !utf8.ValidString(m.Title) {
				t.Errorf("zip session %s has invalid UTF-8 title: %q", m.ID, m.Title)
			}
		}
	}

	// 4. Antigravity dump --tools-only must clean quoted escaped paths
	outAgy, stderr, err := runCLI(t, bin, home, "dump", "cccc1111", "--tools-only")
	if err != nil {
		t.Fatalf("dump cccc1111 --tools-only failed: %v\nstderr: %s", err, stderr)
	}
	var agyTurn model.Turn
	if err := json.Unmarshal([]byte(strings.TrimSpace(outAgy)), &agyTurn); err != nil {
		t.Fatalf("unmarshal agy turn: %v: %s", err, outAgy)
	}
	if len(agyTurn.Files) != 1 || agyTurn.Files[0] != "C:/Users/demo/project/handler.go" {
		t.Errorf("expected cleaned path C:/Users/demo/project/handler.go, got: %#v", agyTurn.Files)
	}

	// 5. Claude dump --user-only must filter <system-reminder> and <agent-message>
	outUser, stderr, err := runCLI(t, bin, home, "dump", "aaaa1111", "--user-only")
	if err != nil {
		t.Fatalf("dump aaaa1111 --user-only failed: %v\nstderr: %s", err, stderr)
	}
	if strings.Contains(outUser, "system-reminder") || strings.Contains(outUser, "agent-message") {
		t.Errorf("expected system-reminder and agent-message filtered out, got:\n%s", outUser)
	}
}

// H3: scan --since uncapped by default, --engine/--project filters; dump --tail/--from/--to/--max-chars/--with-args.
func TestH3_NativeFiltersSlicingAndToolArgs(t *testing.T) {
	bin := buildTestBinary(t)
	home, _ := setupSyntheticHome(t)

	// 1. scan --since 7d without --limit must return all 27 non-subagent sessions (not capped at 20)
	outAll, stderr, err := runCLI(t, bin, home, "scan", "--since", "7d", "--json")
	if err != nil {
		t.Fatalf("scan --since 7d failed: %v\nstderr: %s", err, stderr)
	}
	allLines := strings.Split(strings.TrimSpace(outAll), "\n")
	if len(allLines) != 27 {
		t.Errorf("expected all 27 sessions when --since is set without --limit, got %d", len(allLines))
	}

	// 2. scan --since 7d --limit 5 must honor explicit limit
	outLim, _, err := runCLI(t, bin, home, "scan", "--since", "7d", "--limit", "5", "--json")
	if err != nil {
		t.Fatalf("scan --limit 5 failed: %v", err)
	}
	if n := len(strings.Split(strings.TrimSpace(outLim), "\n")); n != 5 {
		t.Errorf("expected 5 sessions with explicit --limit 5, got %d", n)
	}

	// 3. scan --engine antigravity & --project alpha-app
	outEng, stderr, err := runCLI(t, bin, home, "scan", "--since", "7d", "--engine", "antigravity", "--json")
	if err != nil {
		t.Fatalf("scan --engine antigravity failed: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(outEng, `"id":"cccc1111"`) || strings.Contains(outEng, `"id":"aaaa1111"`) {
		t.Errorf("unexpected --engine antigravity output:\n%s", outEng)
	}

	outProj, stderr, err := runCLI(t, bin, home, "scan", "--since", "7d", "--project", "alpha-app", "--json")
	if err != nil {
		t.Fatalf("scan --project alpha-app failed: %v\nstderr: %s", err, stderr)
	}
	if n := len(strings.Split(strings.TrimSpace(outProj), "\n")); n != 1 || !strings.Contains(outProj, `"id":"aaaa1111"`) {
		t.Errorf("expected only aaaa1111 for --project alpha-app, got:\n%s", outProj)
	}

	// 4. dump --tail 2 placed AFTER session ID (value flag after positional arg!)
	outTail, stderr, err := runCLI(t, bin, home, "dump", "aaaa1111", "--user-only", "--tail", "2")
	if err != nil {
		t.Fatalf("dump --tail 2 failed: %v\nstderr: %s", err, stderr)
	}
	tailLines := strings.Split(strings.TrimSpace(outTail), "\n")
	if len(tailLines) != 2 || !strings.Contains(tailLines[0], "第三句") || !strings.Contains(tailLines[1], "第四句") {
		t.Errorf("expected last 2 user turns (第三句, 第四句), got:\n%s", outTail)
	}

	// 5. dump --from / --to / --max-chars
	outRange, stderr, err := runCLI(t, bin, home, "dump", "aaaa1111", "--from", "5", "--to", "7", "--max-chars", "12")
	if err != nil {
		t.Fatalf("dump --from/--to/--max-chars failed: %v\nstderr: %s", err, stderr)
	}
	sc := bufio.NewScanner(strings.NewReader(outRange))
	rangeCount := 0
	for sc.Scan() {
		var tr model.Turn
		if err := json.Unmarshal(sc.Bytes(), &tr); err != nil {
			t.Fatalf("invalid json: %v", err)
		}
		rangeCount++
		if tr.Index < 5 || tr.Index > 7 {
			t.Errorf("turn index %d out of [5,7]", tr.Index)
		}
		if tr.Content != "" {
			if !utf8.ValidString(tr.Content) {
				t.Errorf("truncated content invalid UTF-8: %q", tr.Content)
			}
			if utf8.RuneCountInString(strings.TrimSuffix(tr.Content, "...")) > 12 {
				t.Errorf("content exceeded max-chars=12: %q", tr.Content)
			}
		}
	}
	if rangeCount == 0 {
		t.Errorf("expected at least 1 turn in index range [5,7], got 0")
	}

	// 6. dump --tools-only --with-args (both Claude and Antigravity)
	outArgsClaude, stderr, err := runCLI(t, bin, home, "dump", "aaaa1111", "--tools-only", "--with-args")
	if err != nil {
		t.Fatalf("dump claude --with-args failed: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(outArgsClaude, "go test ./...") || !strings.Contains(outArgsClaude, "D:/Workspace/alpha-app/main.go") {
		t.Errorf("expected Claude tool args in --with-args output, got:\n%s", outArgsClaude)
	}

	outArgsAgy, stderr, err := runCLI(t, bin, home, "dump", "cccc1111", "--tools-only", "--with-args")
	if err != nil {
		t.Fatalf("dump agy --with-args failed: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(outArgsAgy, "C:/Users/demo/project/handler.go") || !strings.Contains(outArgsAgy, "go test ./...") {
		t.Errorf("expected Antigravity cleaned tool args in --with-args output, got:\n%s", outArgsAgy)
	}
}

// Edge Probes: invalid regex, missing session, Windows drive-colon zip target, out-of-range tail/from-to, empty HOME.
func TestEdgeProbes(t *testing.T) {
	bin := buildTestBinary(t)
	home, zipFile := setupSyntheticHome(t)

	// 1. Missing session must exit non-zero with clear stderr
	_, stderr, err := runCLI(t, bin, home, "dump", "nonexistent-sid-9999")
	if err == nil || !strings.Contains(stderr, "not found") {
		t.Errorf("expected non-zero exit and 'not found' stderr for missing session, err=%v stderr=%q", err, stderr)
	}

	// 2. Invalid regex must exit non-zero with clear stderr
	_, stderr, err = runCLI(t, bin, home, "grep", "[unclosed", "--session", "aaaa1111")
	if err == nil || !strings.Contains(stderr, "Invalid regex") {
		t.Errorf("expected non-zero exit for invalid regex, err=%v stderr=%q", err, stderr)
	}

	// 3. Windows drive-letter path inside zip:entry target (e.g. C:\...\archive.zip:entry)
	zipEntry := zipFile + ":eeee1111-2222-3333-4444-555566667777/.system_generated/logs/transcript.jsonl"
	outZipDump, stderr, err := runCLI(t, bin, home, "dump", zipEntry, "--user-only", "--max-chars", "25")
	if err != nil {
		t.Fatalf("dump Windows zip:entry failed: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(outZipDump, "封存檔裡的中文長標題") || !utf8.ValidString(outZipDump) {
		t.Errorf("unexpected zip:entry dump output: %q", outZipDump)
	}

	// 4. --from > --to returns empty stdout with exit 0 (no crash)
	outEmpty, stderr, err := runCLI(t, bin, home, "dump", "aaaa1111", "--from", "100", "--to", "50")
	if err != nil || strings.TrimSpace(outEmpty) != "" {
		t.Errorf("expected empty output and exit 0 for from>to, err=%v out=%q stderr=%q", err, outEmpty, stderr)
	}

	// 5. --tail larger than total turns returns all available turns cleanly
	outTailBig, stderr, err := runCLI(t, bin, home, "dump", "aaaa1111", "--user-only", "--tail", "999")
	if err != nil {
		t.Fatalf("dump --tail 999 failed: %v\nstderr: %s", err, stderr)
	}
	if n := len(strings.Split(strings.TrimSpace(outTailBig), "\n")); n != 4 {
		t.Errorf("expected all 4 real user turns for --tail 999, got %d:\n%s", n, outTailBig)
	}

	// 6. Empty HOME directory must not crash scan or grep
	emptyHome := t.TempDir()
	_, stderr, err = runCLI(t, bin, emptyHome, "scan", "--since", "7d", "--json")
	if err != nil {
		t.Errorf("scan on empty HOME failed: %v\nstderr: %s", err, stderr)
	}
	_, stderr, err = runCLI(t, bin, emptyHome, "grep", "anything", "--since", "7d")
	if err != nil {
		t.Errorf("grep on empty HOME failed: %v\nstderr: %s", err, stderr)
	}
}

