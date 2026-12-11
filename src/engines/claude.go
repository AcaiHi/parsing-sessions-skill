package engines

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"parsing-sessions/model"
)

var (
	editTools = map[string]bool{
		"Edit": true, "Write": true, "MultiEdit": true, "NotebookEdit": true,
		"write_file": true, "edit_file": true,
	}
	userRequestRegex = regexp.MustCompile(`(?s)<USER_REQUEST>(.*?)</USER_REQUEST>`)
)

func CleanUserPrompt(raw string) string {
	raw = strings.TrimSpace(raw)
	// 過濾 Claude Code 自動注入於 role="user" 的系統/技能展開/子代理回報/自動壓縮區塊
	if strings.HasPrefix(raw, "Another Claude session sent a message:") ||
		strings.HasPrefix(raw, "Base directory for this skill:") ||
		strings.HasPrefix(raw, "This session is being continued from a previous conversation") ||
		strings.HasPrefix(raw, "<local-command-") ||
		strings.HasPrefix(raw, "<command-name>") ||
		strings.HasPrefix(raw, "<task-notification>") ||
		strings.HasPrefix(raw, "<system-reminder>") ||
		strings.HasPrefix(raw, "<agent-message") ||
		strings.HasPrefix(raw, "<cross-session-message") ||
		strings.HasPrefix(raw, "<SYSTEM_MESSAGE>") {
		return ""
	}
	if m := userRequestRegex.FindStringSubmatch(raw); len(m) > 1 {
		return strings.TrimSpace(m[1])
	}
	lines := strings.Split(raw, "\n")
	var valid []string
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		if strings.HasPrefix(trimmed, "<ADDITIONAL_METADATA>") ||
			strings.HasPrefix(trimmed, "<SYSTEM_MESSAGE>") ||
			strings.HasPrefix(trimmed, "<RULE[") {
			break
		}
		valid = append(valid, l)
	}
	return strings.TrimSpace(strings.Join(valid, "\n"))
}

func FormatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	hours := int(d.Hours())
	mins := int(d.Minutes()) % 60
	return fmt.Sprintf("%dh%02dm", hours, mins)
}

type ClaudeEngine struct {
	ProjectsDir string
}

type fileCandidate struct {
	path    string
	proj    string
	id      string
	modTime time.Time
}

func (c *ClaudeEngine) Scan(limit int, since time.Time) ([]model.SessionMeta, error) {
	if _, err := os.Stat(c.ProjectsDir); os.IsNotExist(err) {
		return nil, nil
	}
	entries, err := os.ReadDir(c.ProjectsDir)
	if err != nil {
		return nil, err
	}

	var candidates []fileCandidate
	for _, proj := range entries {
		if !proj.IsDir() {
			continue
		}
		pName := proj.Name()
		// 排除 AppData-Local-Temp 等系統暫存或自動审查 Hook 目錄噪音
		if strings.Contains(pName, "AppData-Local-Temp") {
			continue
		}
		pDir := filepath.Join(c.ProjectsDir, pName)
		files, err := os.ReadDir(pDir)
		if err != nil {
			continue
		}
		for _, f := range files {
			if !strings.HasSuffix(f.Name(), ".jsonl") {
				continue
			}
			info, err := f.Info()
			if err != nil {
				continue
			}
			mtime := info.ModTime()
			if !since.IsZero() && mtime.Before(since) {
				continue
			}
			candidates = append(candidates, fileCandidate{
				path:    filepath.Join(pDir, f.Name()),
				proj:    proj.Name(),
				id:      strings.TrimSuffix(f.Name(), ".jsonl"),
				modTime: mtime,
			})
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].modTime.After(candidates[j].modTime)
	})

	maxToScan := len(candidates)
	if limit > 0 {
		maxToScan = limit * 3
		if maxToScan > len(candidates) {
			maxToScan = len(candidates)
		}
	}

	var results []model.SessionMeta
	for i := 0; i < maxToScan; i++ {
		cand := candidates[i]
		meta := scanClaudeFile(cand.path, cand.proj, cand.id)
		if meta != nil {
			// 過濾掉單次 Hook 呼叫或空白噪音
			if meta.MessageCount <= 1 && strings.Contains(meta.Title, "你是程式碼註解審查員") {
				continue
			}
			results = append(results, *meta)
		}
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].End.After(results[j].End)
	})
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

func scanClaudeFile(path, project, id string) *model.SessionMeta {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()

	var firstTs, lastTs time.Time
	var title, firstPrompt string
	msgCount := 0
	filesTouched := make(map[string]bool)

	scanner := bufio.NewScanner(file)
	buf := make([]byte, 1024*1024)
	scanner.Buffer(buf, 10*1024*1024)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var r struct {
			Type      string          `json:"type"`
			Timestamp string          `json:"timestamp"`
			Title     string          `json:"title"`
			AITitle   string          `json:"aiTitle"`
			Message   json.RawMessage `json:"message"`
		}
		if err := json.Unmarshal(line, &r); err != nil {
			continue
		}
		if r.Timestamp != "" {
			t, err := time.Parse(time.RFC3339, r.Timestamp)
			if err == nil {
				if firstTs.IsZero() || t.Before(firstTs) {
					firstTs = t
				}
				if t.After(lastTs) {
					lastTs = t
				}
			}
		}
		if r.Type == "ai-title" {
			if r.AITitle != "" {
				title = r.AITitle
			} else if r.Title != "" {
				title = r.Title
			}
		}
		if r.Type == "user" {
			msgCount++
			if firstPrompt == "" {
				firstPrompt = extractClaudeContent(r.Message)
			}
		}
		if r.Type == "assistant" {
			extractClaudeFiles(r.Message, filesTouched)
		}
	}

	displayTitle := title
	if displayTitle == "" {
		displayTitle = firstPrompt
	}
	displayTitle = FormatTitle(displayTitle, 57)
	sid := NormalizeSID(id)

	return &model.SessionMeta{
		ID:           sid,
		Engine:       "claude",
		Start:        firstTs,
		End:          lastTs,
		Duration:     FormatDuration(lastTs.Sub(firstTs)),
		MessageCount: msgCount,
		FilesChanged: len(filesTouched),
		Title:        displayTitle,
		Path:         filepath.ToSlash(path),
	}
}

func extractClaudeContent(raw json.RawMessage) string {
	var m struct {
		Content interface{} `json:"content"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return ""
	}
	switch v := m.Content.(type) {
	case string:
		return CleanUserPrompt(v)
	case []interface{}:
		var sb strings.Builder
		for _, b := range v {
			if bm, ok := b.(map[string]interface{}); ok {
				if bm["type"] == "text" {
					if txt, ok := bm["text"].(string); ok {
						sb.WriteString(txt)
						sb.WriteString("\n")
					}
				}
			}
		}
		return CleanUserPrompt(sb.String())
	}
	return ""
}

func extractClaudeFiles(raw json.RawMessage, files map[string]bool) {
	var m struct {
		Content []struct {
			Type  string                 `json:"type"`
			Name  string                 `json:"name"`
			Input map[string]interface{} `json:"input"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return
	}
	for _, b := range m.Content {
		if b.Type == "tool_use" && editTools[b.Name] {
			if fp, ok := b.Input["file_path"].(string); ok && fp != "" {
				files[filepath.ToSlash(fp)] = true
			}
		}
	}
}

// errorSnippetRunes 限制每筆錯誤輸出的長度，避免整段 stack trace 或大檔內容灌進 dump
const errorSnippetRunes = 300

type claudeToolError struct {
	toolUseID string
	text      string
}

// extractClaudeToolErrors 取出 user 行 content 陣列裡 is_error 為 true 的 tool_result。
// tool_result 的 content 可能是字串，也可能是 [{type:text,text}] 陣列。
func extractClaudeToolErrors(raw json.RawMessage) []claudeToolError {
	var m struct {
		Content []json.RawMessage `json:"content"`
	}
	// content 為字串（一般提問）時 Unmarshal 會失敗，代表這行沒有工具結果
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	var out []claudeToolError
	for _, rawBlock := range m.Content {
		var b struct {
			Type      string          `json:"type"`
			ToolUseID string          `json:"tool_use_id"`
			IsError   bool            `json:"is_error"`
			Content   json.RawMessage `json:"content"`
		}
		if err := json.Unmarshal(rawBlock, &b); err != nil {
			continue
		}
		if b.Type != "tool_result" || !b.IsError {
			continue
		}
		out = append(out, claudeToolError{
			toolUseID: b.ToolUseID,
			text:      truncateRunes(toolResultText(b.Content), errorSnippetRunes),
		})
	}
	return out
}

func toolResultText(raw json.RawMessage) string {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err != nil {
		return ""
	}
	var texts []string
	for _, p := range parts {
		if p.Type == "text" && p.Text != "" {
			texts = append(texts, p.Text)
		}
	}
	return strings.TrimSpace(strings.Join(texts, "\n"))
}

// truncateRunes 以字元而非位元組截斷，避免把中文切成不合法的 UTF-8
func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "..."
}

// Dump 開啟 Claude Code transcript 檔並以 NDJSON 輸出標準化後的步驟
func (c *ClaudeEngine) Dump(target string, userOnly, toolsOnly, errorsOnly bool, w io.Writer) error {
	return c.DumpWithOptions(target, model.DumpOptions{
		UserOnly:   userOnly,
		ToolsOnly:  toolsOnly,
		ErrorsOnly: errorsOnly,
	}, w)
}

// DumpWithOptions 開啟 Claude Code transcript 檔並依選項過濾、切片與輸出 NDJSON
func (c *ClaudeEngine) DumpWithOptions(target string, opts model.DumpOptions, w io.Writer) error {
	file, err := os.Open(target)
	if err != nil {
		return err
	}
	defer file.Close()
	return DumpClaudeStreamWithOptions(file, opts, w)
}

func DumpClaudeStream(r io.Reader, userOnly, toolsOnly, errorsOnly bool, w io.Writer) error {
	return DumpClaudeStreamWithOptions(r, model.DumpOptions{
		UserOnly:   userOnly,
		ToolsOnly:  toolsOnly,
		ErrorsOnly: errorsOnly,
	}, w)
}

func DumpClaudeStreamWithOptions(r io.Reader, opts model.DumpOptions, w io.Writer) error {
	scanner := bufio.NewScanner(r)
	buf := make([]byte, 1024*1024)
	scanner.Buffer(buf, 10*1024*1024)

	stepIdx := 0
	emitter := newTurnEmitter(opts, w)
	defer emitter.Flush()
	// 失敗的 tool_result 只帶 tool_use_id，工具名稱要從先前 assistant 行的 tool_use 對回來
	toolNamesByID := make(map[string]string)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var r struct {
			Type      string          `json:"type"`
			Timestamp string          `json:"timestamp"`
			Message   json.RawMessage `json:"message"`
		}
		if err := json.Unmarshal(line, &r); err != nil {
			continue
		}

		if r.Type == "user" {
			stepIdx++
			// 只認 type 為 user 的行；api-request-blob 等行是請求內容的副本，計入會重複
			if opts.ErrorsOnly {
				for _, e := range extractClaudeToolErrors(r.Message) {
					turn := model.Turn{
						Index:     stepIdx,
						Timestamp: r.Timestamp,
						Role:      "error",
						IsError:   true,
						ErrorMsg:  e.text,
					}
					if name := toolNamesByID[e.toolUseID]; name != "" {
						turn.Tools = []string{name}
					}
					emitter.Emit(turn)
				}
			}
			prompt := extractClaudeContent(r.Message)
			if prompt == "" || opts.ToolsOnly || opts.ErrorsOnly {
				continue
			}
			turn := model.Turn{
				Index:     stepIdx,
				Timestamp: r.Timestamp,
				Role:      "user",
				Content:   prompt,
			}
			emitter.Emit(turn)
		} else if r.Type == "assistant" {
			stepIdx++
			var m struct {
				Content []struct {
					Type    string                 `json:"type"`
					ID      string                 `json:"id"`
					Text    string                 `json:"text"`
					Name    string                 `json:"name"`
					Input   map[string]interface{} `json:"input"`
					IsError bool                   `json:"is_error"`
				} `json:"content"`
			}
			_ = json.Unmarshal(r.Message, &m)
			var toolNames []string
			var toolArgs []string
			var files []string
			var textParts []string
			hasError := false

			for _, b := range m.Content {
				if b.Type == "tool_use" {
					toolNames = append(toolNames, b.Name)
					if opts.WithArgs {
						toolArgs = append(toolArgs, FormatToolCallSummary(b.Name, b.Input))
					}
					if b.ID != "" {
						toolNamesByID[b.ID] = b.Name
					}
					if editTools[b.Name] {
						if fp, ok := b.Input["file_path"].(string); ok && fp != "" {
							files = append(files, CleanArgPath(fp))
						}
					}
				} else if b.Type == "text" && b.Text != "" {
					textParts = append(textParts, b.Text)
				}
				if b.IsError {
					hasError = true
				}
			}

			if opts.UserOnly || (opts.ToolsOnly && len(toolNames) == 0) || (opts.ErrorsOnly && !hasError) {
				continue
			}

			role := "assistant"
			if len(toolNames) > 0 && len(textParts) == 0 {
				role = "tool"
			}
			turn := model.Turn{
				Index:     stepIdx,
				Timestamp: r.Timestamp,
				Role:      role,
				Content:   strings.Join(textParts, "\n"),
				Tools:     toolNames,
				ToolArgs:  toolArgs,
				Files:     files,
				IsError:   hasError,
			}
			emitter.Emit(turn)
		}
	}
	return nil
}

func (c *ClaudeEngine) Grep(pattern string, target string, re *regexp.Regexp, w io.Writer) error {
	return c.GrepWithOptions(pattern, target, re, model.GrepOptions{}, w)
}

func (c *ClaudeEngine) GrepWithOptions(pattern string, target string, re *regexp.Regexp, opts model.GrepOptions, w io.Writer) error {
	file, err := os.Open(target)
	if err != nil {
		return err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	buf := make([]byte, 1024*1024)
	scanner.Buffer(buf, 10*1024*1024)

	stepIdx := 0
	enc := json.NewEncoder(w)
	sid := NormalizeSID(filepath.Base(target))

	for scanner.Scan() {
		line := scanner.Bytes()
		stepIdx++
		if !re.Match(line) {
			continue
		}
		var r struct {
			Type      string `json:"type"`
			Timestamp string `json:"timestamp"`
		}
		_ = json.Unmarshal(line, &r)
		if !opts.IncludeSystem && IsClaudeSystemNoise(line, r.Type) {
			continue
		}
		hit := model.GrepHit{
			SessionID: sid,
			Index:     stepIdx,
			Timestamp: r.Timestamp,
			Role:      r.Type,
			Snippet:   CenteredSnippet(string(line), re, opts.ContextRunes),
		}
		_ = enc.Encode(hit)
	}
	return nil
}
