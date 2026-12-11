package engines

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"parsing-sessions/model"
)

const defaultGrepContextRunes = 80

// NormalizeSID 統一將 session 檔名或 UUID 標準化為 8 碼短 ID
func NormalizeSID(raw string) string {
	s := strings.TrimSuffix(raw, ".jsonl")
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

// FormatTitle 將多行提示壓為單行並以字元數安全截斷，避免破壞表格對齊或切斷 UTF-8
func FormatTitle(raw string, maxRunes int) string {
	single := strings.Join(strings.Fields(raw), " ")
	return truncateRunes(single, maxRunes)
}

// CleanArgString 解開 Antigravity transcript 中可能多包一層 JSON 引號的參數值
func CleanArgString(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if unq, err := strconv.Unquote(s); err == nil {
			s = unq
		} else {
			s = strings.Trim(s, `"`)
			s = strings.ReplaceAll(s, `\\`, `\`)
		}
	}
	return s
}

// CleanArgPath 清洗工具參數中的檔案路徑（去除多餘引號與跳脫反斜線，統一轉為正斜線）
func CleanArgPath(raw string) string {
	s := CleanArgString(raw)
	if s == "" {
		return ""
	}
	s = filepath.ToSlash(s)
	// 將 Windows 雙反斜線遺留形成的連續斜線壓成單斜線（保留 http:// 等協定）
	if !strings.Contains(s, "://") {
		for strings.Contains(s, "//") {
			s = strings.ReplaceAll(s, "//", "/")
		}
	}
	return s
}

// FormatToolCallSummary 將工具名稱與關鍵參數壓縮成單行可讀摘要（供 --with-args 使用）
func FormatToolCallSummary(name string, args map[string]interface{}) string {
	if len(args) == 0 {
		return name
	}
	// 依常見工具參數優先順序抽取最具資訊量的鍵值
	for _, k := range []string{"file_path", "Path", "path"} {
		if v, ok := args[k].(string); ok && strings.TrimSpace(v) != "" {
			return fmt.Sprintf("%s(%s)", name, truncateRunes(CleanArgPath(v), 120))
		}
	}
	for _, k := range []string{"command", "CommandLine"} {
		if v, ok := args[k].(string); ok && strings.TrimSpace(v) != "" {
			oneLine := strings.ReplaceAll(CleanArgString(v), "\n", " ; ")
			return fmt.Sprintf("%s(%s)", name, truncateRunes(oneLine, 120))
		}
	}
	for _, k := range []string{"pattern", "Query", "query", "Url", "url", "skill"} {
		if v, ok := args[k].(string); ok && strings.TrimSpace(v) != "" {
			return fmt.Sprintf("%s(%s=%s)", name, k, truncateRunes(CleanArgString(v), 100))
		}
	}
	// 其他工具：依字母序取第一個非空字串參數
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if v, ok := args[k].(string); ok && strings.TrimSpace(v) != "" {
			oneLine := strings.ReplaceAll(CleanArgString(v), "\n", " ")
			return fmt.Sprintf("%s(%s=%s)", name, k, truncateRunes(oneLine, 80))
		}
	}
	return name
}

// CenteredSnippet 以正則匹配位置為中心前後擷取合法 UTF-8 片段，確保關鍵字可見不亂碼
func CenteredSnippet(line string, re *regexp.Regexp, radius int) string {
	if radius <= 0 {
		radius = defaultGrepContextRunes
	}
	loc := re.FindStringIndex(line)
	if loc == nil {
		return truncateRunes(line, radius*2)
	}
	prefixRunes := utf8.RuneCountInString(line[:loc[0]])
	matchRunes := utf8.RuneCountInString(line[loc[0]:loc[1]])
	runes := []rune(line)

	start := prefixRunes - radius
	if start < 0 {
		start = 0
	}
	end := prefixRunes + matchRunes + radius
	if end > len(runes) {
		end = len(runes)
	}

	var sb strings.Builder
	if start > 0 {
		sb.WriteString("...")
	}
	sb.WriteString(string(runes[start:end]))
	if end < len(runes) {
		sb.WriteString("...")
	}
	return sb.String()
}

// IsClaudeSystemNoise 判斷 Claude transcript 行是否為系統注入噪音（技能列表、請求副本、佇列事件）
func IsClaudeSystemNoise(line []byte, recordType string) bool {
	switch recordType {
	case "api-request-blob", "queue-operation":
		return true
	case "attachment":
		var a struct {
			Attachment struct {
				Type string `json:"type"`
			} `json:"attachment"`
		}
		if err := json.Unmarshal(line, &a); err == nil {
			switch a.Attachment.Type {
			case "skill_listing", "invoked_skills", "queued_command":
				return true
			}
		}
	}
	return false
}

// turnEmitter 統一處理 dump 的 --from / --to / --max-chars / --tail 過濾與 NDJSON 輸出
type turnEmitter struct {
	opts model.DumpOptions
	enc  *json.Encoder
	buf  []model.Turn
}

func newTurnEmitter(opts model.DumpOptions, w io.Writer) *turnEmitter {
	return &turnEmitter{
		opts: opts,
		enc:  json.NewEncoder(w),
	}
}

func (e *turnEmitter) Emit(t model.Turn) {
	if e.opts.From > 0 && t.Index < e.opts.From {
		return
	}
	if e.opts.To > 0 && t.Index > e.opts.To {
		return
	}
	if e.opts.MaxChars > 0 {
		if t.Content != "" {
			t.Content = truncateRunes(t.Content, e.opts.MaxChars)
		}
		if t.ErrorMsg != "" {
			t.ErrorMsg = truncateRunes(t.ErrorMsg, e.opts.MaxChars)
		}
	}
	if e.opts.Tail > 0 {
		e.buf = append(e.buf, t)
		if len(e.buf) > e.opts.Tail {
			e.buf = e.buf[len(e.buf)-e.opts.Tail:]
		}
		return
	}
	_ = e.enc.Encode(t)
}

func (e *turnEmitter) Flush() {
	for _, t := range e.buf {
		_ = e.enc.Encode(t)
	}
	e.buf = nil
}
