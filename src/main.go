package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"parsing-sessions/engines"
	"parsing-sessions/model"
)

func getUserHome() string {
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		return home
	}
	if p := os.Getenv("USERPROFILE"); p != "" {
		return p
	}
	if h := os.Getenv("HOME"); h != "" {
		return h
	}
	return "."
}

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	cmd := os.Args[1]
	switch cmd {
	case "scan":
		runScan(os.Args[2:])
	case "dump":
		runDump(os.Args[2:])
	case "grep":
		runGrep(os.Args[2:])
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n", cmd)
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`parse-session: Fast Unix Core for LLM Session Intelligence (Claude & Antigravity)

Usage:
  parse-session scan [--zip <path>] [--since <date|7d|24h>] [--limit <N>] [--engine <claude|antigravity|zip>] [--project <substr>] [--include-subagents] [--json]
  parse-session dump <SESSION_OR_PATH> [--user-only] [--tools-only] [--errors-only] [--with-args] [--tail <N>] [--from <idx>] [--to <idx>] [--max-chars <N>]
  parse-session grep <PATTERN> [--session <SESSION_OR_PATH>] [--zip <path>] [--since <date|7d|24h>] [--limit <N>] [--include-system] [-i]`)
}

// reorderFlags 將分散在 positional 參數前後的 flag 集中到前端，避免 Go 標準 flag.FlagSet.Parse 遇到第一個位置參數就停止解析。
func reorderFlags(args []string, valueFlags map[string]bool) []string {
	var flags []string
	var positionals []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positionals = append(positionals, args[i:]...)
			break
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			name := strings.TrimLeft(arg, "-")
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				flags = append(flags, arg)
				continue
			}
			flags = append(flags, arg)
			if valueFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		} else {
			positionals = append(positionals, arg)
		}
	}
	return append(flags, positionals...)
}

func effectiveTime(m model.SessionMeta) time.Time {
	if !m.End.IsZero() {
		return m.End
	}
	return m.Start
}

func normalizeEngineFilter(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "agy" {
		return "antigravity"
	}
	return s
}

func matchEngine(metaEngine, filter string) bool {
	if filter == "" {
		return true
	}
	me := strings.ToLower(metaEngine)
	if filter == "zip" {
		return strings.HasPrefix(me, "zip")
	}
	return me == filter
}

// ---------------- scan ----------------

func runScan(args []string) {
	fs := flag.NewFlagSet("scan", flag.ExitOnError)
	zipPath := fs.String("zip", "", "Scan a specific zip file")
	sinceStr := fs.String("since", "", "Filter since date (YYYY-MM-DD or 7d, 24h)")
	limit := fs.Int("limit", 20, "Max items (0 = no limit; defaults to 0 when --since is set)")
	jsonOut := fs.Bool("json", false, "Output NDJSON instead of table")
	engineFilter := fs.String("engine", "", "Filter by engine (claude, antigravity/agy, zip)")
	projectFilter := fs.String("project", "", "Filter sessions whose path contains substring (case-insensitive)")
	includeSubagents := fs.Bool("include-subagents", false, "Include Antigravity subagent sessions with 0 user messages")

	ordered := reorderFlags(args, map[string]bool{
		"zip": true, "since": true, "limit": true, "engine": true, "project": true,
	})
	_ = fs.Parse(ordered)

	limitExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "limit" {
			limitExplicit = true
		}
	})
	effectiveLimit := *limit
	if *sinceStr != "" && !limitExplicit {
		effectiveLimit = 0
	}

	engWant := normalizeEngineFilter(*engineFilter)
	projSub := strings.ToLower(strings.TrimSpace(*projectFilter))
	since := parseSince(*sinceStr)

	// 若後面還要做 --project 或子代理過濾，單引擎掃描先不提前截斷以免漏掉匹配項
	perEngineLimit := effectiveLimit
	if projSub != "" || !*includeSubagents {
		perEngineLimit = 0
	}

	var metas []model.SessionMeta
	home := getUserHome()

	if engWant == "" || engWant == "claude" {
		claudeDir := filepath.Join(home, ".claude", "projects")
		claudeEng := &engines.ClaudeEngine{ProjectsDir: claudeDir}
		cMetas, _ := claudeEng.Scan(perEngineLimit, since)
		metas = append(metas, cMetas...)
	}

	if engWant == "" || engWant == "antigravity" {
		agyDirs := []string{
			filepath.Join(home, ".gemini", "antigravity-cli", "brain"),
			filepath.Join(home, ".gemini", "antigravity", "brain"),
		}
		agyEng := &engines.AntigravityEngine{BrainDirs: agyDirs}
		aMetas, _ := agyEng.Scan(perEngineLimit, since)
		metas = append(metas, aMetas...)
	}

	if engWant == "" || engWant == "zip" {
		if *zipPath != "" {
			zEng := &engines.ZipEngine{ZipPath: *zipPath}
			zMetas, _ := zEng.Scan(perEngineLimit, since)
			metas = append(metas, zMetas...)
		} else {
			// 動態掃描使用者目錄下的存檔 zip (如 brain.zip 或 session_*.zip)，避免寫死單一檔名
			var candidateZips []string
			if matches, err := filepath.Glob(filepath.Join(home, "session_*.zip")); err == nil {
				candidateZips = append(candidateZips, matches...)
			}
			if _, err := os.Stat(filepath.Join(home, "brain.zip")); err == nil {
				candidateZips = append(candidateZips, filepath.Join(home, "brain.zip"))
			}
			for _, zp := range candidateZips {
				zEng := &engines.ZipEngine{ZipPath: zp}
				zMetas, _ := zEng.Scan(5, since)
				metas = append(metas, zMetas...)
			}
		}
	}

	filtered := metas[:0]
	for _, m := range metas {
		if !matchEngine(m.Engine, engWant) {
			continue
		}
		if !*includeSubagents && m.Engine == "antigravity" && m.MessageCount == 0 {
			continue
		}
		if projSub != "" && !strings.Contains(strings.ToLower(m.Path), projSub) {
			continue
		}
		filtered = append(filtered, m)
	}
	metas = filtered

	sort.Slice(metas, func(i, j int) bool {
		return effectiveTime(metas[i]).After(effectiveTime(metas[j]))
	})
	if effectiveLimit > 0 && len(metas) > effectiveLimit {
		metas = metas[:effectiveLimit]
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		for _, m := range metas {
			_ = enc.Encode(m)
		}
		return
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SID\tENGINE\tSTART\tDURATION\tMSGS\tFILES\tTITLE")
	for _, m := range metas {
		startStr := "?"
		if !m.Start.IsZero() {
			startStr = m.Start.Local().Format("2006-01-02 15:04")
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\t%d\t%s\n",
			m.ID, m.Engine, startStr, m.Duration, m.MessageCount, m.FilesChanged, m.Title)
	}
	_ = w.Flush()
}

// ---------------- dump ----------------

func runDump(args []string) {
	fs := flag.NewFlagSet("dump", flag.ExitOnError)
	userOnly := fs.Bool("user-only", false, "Extract only human prompts")
	toolsOnly := fs.Bool("tools-only", false, "Extract only tool calls and modified files")
	errorsOnly := fs.Bool("errors-only", false, "Extract only errors and failures")
	withArgs := fs.Bool("with-args", false, "Include compact tool call arguments (path/command)")
	tail := fs.Int("tail", 0, "Emit only the last N matching turns")
	fromIdx := fs.Int("from", 0, "Emit turns with index >= N")
	toIdx := fs.Int("to", 0, "Emit turns with index <= N")
	maxChars := fs.Int("max-chars", 0, "Truncate content/error_msg to N runes")

	ordered := reorderFlags(args, map[string]bool{
		"tail": true, "from": true, "to": true, "max-chars": true,
	})
	_ = fs.Parse(ordered)

	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "dump requires target SESSION ID or file path")
		os.Exit(1)
	}
	target := fs.Arg(0)
	resolved, engineType := resolveTarget(target)
	if resolved == "" {
		fmt.Fprintf(os.Stderr, "Session or file not found: %s\n", target)
		os.Exit(1)
	}

	opts := model.DumpOptions{
		UserOnly:   *userOnly,
		ToolsOnly:  *toolsOnly,
		ErrorsOnly: *errorsOnly,
		WithArgs:   *withArgs,
		Tail:       *tail,
		From:       *fromIdx,
		To:         *toIdx,
		MaxChars:   *maxChars,
	}

	switch engineType {
	case "claude":
		eng := &engines.ClaudeEngine{}
		if err := eng.DumpWithOptions(resolved, opts, os.Stdout); err != nil {
			fmt.Fprintf(os.Stderr, "dump error: %v\n", err)
			os.Exit(1)
		}
	case "antigravity":
		eng := &engines.AntigravityEngine{}
		if err := eng.DumpWithOptions(resolved, opts, os.Stdout); err != nil {
			fmt.Fprintf(os.Stderr, "dump error: %v\n", err)
			os.Exit(1)
		}
	case "zip":
		eng := &engines.ZipEngine{}
		if err := eng.DumpWithOptions(resolved, opts, os.Stdout); err != nil {
			fmt.Fprintf(os.Stderr, "dump error: %v\n", err)
			os.Exit(1)
		}
	}
}

// ---------------- grep ----------------

func runGrep(args []string) {
	fs := flag.NewFlagSet("grep", flag.ExitOnError)
	sessionTarget := fs.String("session", "", "Filter specific session ID or file")
	zipPath := fs.String("zip", "", "Search inside zip file")
	sinceStr := fs.String("since", "", "Search sessions modified since date (YYYY-MM-DD or 7d, 24h)")
	limit := fs.Int("limit", 50, "Max sessions per engine to search (0 = no limit; defaults to 0 when --since is set)")
	includeSystem := fs.Bool("include-system", false, "Include system noise lines (skill_listing, api-request-blob, queue-operation)")
	_ = fs.Bool("i", true, "Case-insensitive search (enabled by default; kept for Unix grep compatibility)")

	ordered := reorderFlags(args, map[string]bool{
		"session": true, "zip": true, "since": true, "limit": true,
	})
	_ = fs.Parse(ordered)

	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "grep requires a search PATTERN")
		os.Exit(1)
	}
	pattern := fs.Arg(0)
	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Invalid regex pattern: %v\n", err)
		os.Exit(1)
	}

	opts := model.GrepOptions{
		IncludeSystem: *includeSystem,
	}

	if *zipPath != "" {
		zEng := &engines.ZipEngine{ZipPath: *zipPath}
		if err := zEng.GrepWithOptions(pattern, *zipPath, re, opts, os.Stdout); err != nil {
			fmt.Fprintf(os.Stderr, "grep zip error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if *sessionTarget != "" {
		resolved, engineType := resolveTarget(*sessionTarget)
		if resolved == "" {
			fmt.Fprintf(os.Stderr, "Target session not found: %s\n", *sessionTarget)
			os.Exit(1)
		}
		switch engineType {
		case "claude":
			eng := &engines.ClaudeEngine{}
			_ = eng.GrepWithOptions(pattern, resolved, re, opts, os.Stdout)
		case "antigravity":
			eng := &engines.AntigravityEngine{}
			_ = eng.GrepWithOptions(pattern, resolved, re, opts, os.Stdout)
		default:
			eng := &engines.ZipEngine{}
			_ = eng.GrepWithOptions(pattern, resolved, re, opts, os.Stdout)
		}
		return
	}

	limitExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "limit" {
			limitExplicit = true
		}
	})
	effectiveLimit := *limit
	if *sinceStr != "" && !limitExplicit {
		effectiveLimit = 0
	}
	since := parseSince(*sinceStr)

	// 全域 grep
	home := getUserHome()
	claudeDir := filepath.Join(home, ".claude", "projects")
	claudeEng := &engines.ClaudeEngine{ProjectsDir: claudeDir}
	cMetas, _ := claudeEng.Scan(effectiveLimit, since)
	for _, m := range cMetas {
		_ = claudeEng.GrepWithOptions(pattern, m.Path, re, opts, os.Stdout)
	}

	agyDirs := []string{
		filepath.Join(home, ".gemini", "antigravity-cli", "brain"),
		filepath.Join(home, ".gemini", "antigravity", "brain"),
	}
	agyEng := &engines.AntigravityEngine{BrainDirs: agyDirs}
	aMetas, _ := agyEng.Scan(effectiveLimit, since)
	for _, m := range aMetas {
		_ = agyEng.GrepWithOptions(pattern, m.Path, re, opts, os.Stdout)
	}
}

func resolveTarget(target string) (string, string) {
	if strings.Contains(strings.ToLower(target), ".zip:") {
		return target, "zip"
	}
	if strings.HasSuffix(strings.ToLower(target), ".zip") {
		return target, "zip"
	}
	if fi, err := os.Stat(target); err == nil && !fi.IsDir() {
		if strings.Contains(target, "antigravity") || strings.Contains(target, "transcript.jsonl") {
			return target, "antigravity"
		}
		return target, "claude"
	}

	home := getUserHome()
	for _, b := range []string{
		filepath.Join(home, ".gemini", "antigravity-cli", "brain"),
		filepath.Join(home, ".gemini", "antigravity", "brain"),
	} {
		entries, err := os.ReadDir(b)
		if err == nil {
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), target) {
					tPath := filepath.Join(b, e.Name(), ".system_generated", "logs", "transcript.jsonl")
					if _, err := os.Stat(tPath); err == nil {
						return tPath, "antigravity"
					}
				}
			}
		}
	}

	cDir := filepath.Join(home, ".claude", "projects")
	pEntries, err := os.ReadDir(cDir)
	if err == nil {
		for _, pe := range pEntries {
			if pe.IsDir() {
				files, err := os.ReadDir(filepath.Join(cDir, pe.Name()))
				if err == nil {
					for _, f := range files {
						if !f.IsDir() && strings.HasSuffix(f.Name(), ".jsonl") && strings.HasPrefix(f.Name(), target) {
							return filepath.Join(cDir, pe.Name(), f.Name()), "claude"
						}
					}
				}
			}
		}
	}

	return "", ""
}

func parseSince(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	if strings.HasSuffix(s, "d") {
		var days int
		if _, err := fmt.Sscanf(s, "%dd", &days); err == nil {
			return time.Now().AddDate(0, 0, -days)
		}
	}
	if strings.HasSuffix(s, "h") {
		var hours int
		if _, err := fmt.Sscanf(s, "%dh", &hours); err == nil {
			return time.Now().Add(-time.Duration(hours) * time.Hour)
		}
	}
	t, err := time.Parse("2006-01-02", s)
	if err == nil {
		return t
	}
	return time.Time{}
}
