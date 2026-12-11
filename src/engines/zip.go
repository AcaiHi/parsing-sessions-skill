package engines

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"parsing-sessions/model"
)

type ZipEngine struct {
	ZipPath string
}

func (z *ZipEngine) Scan(limit int, since time.Time) ([]model.SessionMeta, error) {
	r, err := zip.OpenReader(z.ZipPath)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	var results []model.SessionMeta
	for _, f := range r.File {
		cleanName := filepath.ToSlash(f.Name)
		if strings.HasSuffix(cleanName, "transcript.jsonl") || (strings.HasSuffix(cleanName, ".jsonl") && !strings.Contains(cleanName, "/chunks/")) {
			meta := scanZipEntry(f, z.ZipPath)
			if meta != nil {
				if !since.IsZero() && meta.Start.Before(since) {
					continue
				}
				results = append(results, *meta)
			}
		}
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].Start.After(results[j].Start)
	})
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

func scanZipEntry(zf *zip.File, zipPath string) *model.SessionMeta {
	rc, err := zf.Open()
	if err != nil {
		return nil
	}
	defer rc.Close()

	var firstTs, lastTs time.Time
	var firstPrompt, title string
	msgCount := 0
	filesTouched := make(map[string]bool)
	engineType := "zip(agy)"

	scanner := bufio.NewScanner(rc)
	buf := make([]byte, 1024*1024)
	scanner.Buffer(buf, 10*1024*1024)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var r struct {
			StepIndex int             `json:"step_index"`
			Source    string          `json:"source"`
			Type      string          `json:"type"`
			CreatedAt string          `json:"created_at"`
			Timestamp string          `json:"timestamp"`
			Title     string          `json:"title"`
			AITitle   string          `json:"aiTitle"`
			Content   string          `json:"content"`
			Message   json.RawMessage `json:"message"`
			ToolCalls []struct {
				Name string                 `json:"name"`
				Args map[string]interface{} `json:"args"`
			} `json:"tool_calls"`
		}
		if err := json.Unmarshal(line, &r); err != nil {
			continue
		}

		tsStr := r.CreatedAt
		if tsStr == "" {
			tsStr = r.Timestamp
			engineType = "zip(claude)"
		}
		if tsStr != "" {
			t, err := time.Parse(time.RFC3339, tsStr)
			if err == nil {
				if firstTs.IsZero() || t.Before(firstTs) {
					firstTs = t
				}
				if t.After(lastTs) {
					lastTs = t
				}
			}
		}

		if r.Type == "USER_INPUT" {
			msgCount++
			if firstPrompt == "" {
				firstPrompt = CleanUserPrompt(r.Content)
			}
		} else if r.Type == "user" {
			msgCount++
			if firstPrompt == "" {
				firstPrompt = extractClaudeContent(r.Message)
			}
		}

		if r.Type == "ai-title" {
			if r.AITitle != "" {
				title = r.AITitle
			} else if r.Title != "" {
				title = r.Title
			}
		}

		for _, tc := range r.ToolCalls {
			if editTools[tc.Name] {
				for _, key := range []string{"Path", "path", "file_path"} {
					if fp, ok := tc.Args[key].(string); ok && fp != "" {
						if cleaned := CleanArgPath(fp); cleaned != "" {
							filesTouched[cleaned] = true
						}
						break
					}
				}
			}
		}
		if r.Type == "assistant" && len(r.Message) > 0 {
			extractClaudeFiles(r.Message, filesTouched)
		}
	}

	displayTitle := title
	if displayTitle == "" {
		displayTitle = firstPrompt
	}
	displayTitle = FormatTitle(displayTitle, 57)

	sid := filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(zf.Name))))
	if sid == "." || sid == "" || len(sid) < 8 {
		sid = filepath.Base(zf.Name)
	}
	sid = NormalizeSID(sid)

	return &model.SessionMeta{
		ID:           sid,
		Engine:       engineType,
		Start:        firstTs,
		End:          lastTs,
		Duration:     FormatDuration(lastTs.Sub(firstTs)),
		MessageCount: msgCount,
		FilesChanged: len(filesTouched),
		Title:        displayTitle,
		Path:         fmt.Sprintf("%s:%s", filepath.ToSlash(zipPath), zf.Name),
	}
}

func (z *ZipEngine) Dump(target string, userOnly, toolsOnly, errorsOnly bool, w io.Writer) error {
	return z.DumpWithOptions(target, model.DumpOptions{
		UserOnly:   userOnly,
		ToolsOnly:  toolsOnly,
		ErrorsOnly: errorsOnly,
	}, w)
}

func (z *ZipEngine) DumpWithOptions(target string, opts model.DumpOptions, w io.Writer) error {
	zPath, entryName := splitZipTarget(target)

	r, err := zip.OpenReader(zPath)
	if err != nil {
		return err
	}
	defer r.Close()

	var targetFile *zip.File
	for _, f := range r.File {
		if entryName != "" && f.Name == entryName {
			targetFile = f
			break
		}
		if entryName == "" && (strings.HasSuffix(f.Name, "transcript.jsonl") || strings.HasSuffix(f.Name, ".jsonl")) {
			targetFile = f
			break
		}
	}
	if targetFile == nil {
		return fmt.Errorf("entry %s not found in %s", entryName, zPath)
	}

	rc, err := targetFile.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	buf := new(bytes.Buffer)
	tr := io.TeeReader(rc, buf)
	scanner := bufio.NewScanner(tr)
	firstLine := ""
	if scanner.Scan() {
		firstLine = scanner.Text()
	}

	fullReader := io.MultiReader(buf, rc)
	if strings.Contains(firstLine, "step_index") || strings.Contains(firstLine, "USER_INPUT") {
		return DumpAgyStreamWithOptions(fullReader, opts, w)
	}
	return DumpClaudeStreamWithOptions(fullReader, opts, w)
}

// splitZipTarget 安全拆解 Windows 路徑如 C:\a\b.zip:entry（避免把磁碟冒號 C: 誤切）
func splitZipTarget(target string) (string, string) {
	lower := strings.ToLower(target)
	if idx := strings.Index(lower, ".zip:"); idx >= 0 {
		return target[:idx+4], target[idx+5:]
	}
	return target, ""
}

func (z *ZipEngine) Grep(pattern string, target string, re *regexp.Regexp, w io.Writer) error {
	return z.GrepWithOptions(pattern, target, re, model.GrepOptions{}, w)
}

func (z *ZipEngine) GrepWithOptions(pattern string, target string, re *regexp.Regexp, opts model.GrepOptions, w io.Writer) error {
	zPath, _ := splitZipTarget(target)
	r, err := zip.OpenReader(zPath)
	if err != nil {
		return err
	}
	defer r.Close()

	enc := json.NewEncoder(w)
	for _, f := range r.File {
		if strings.HasSuffix(f.Name, "transcript.jsonl") || strings.HasSuffix(f.Name, ".jsonl") {
			rc, err := f.Open()
			if err != nil {
				continue
			}
			scanner := bufio.NewScanner(rc)
			buf := make([]byte, 1024*1024)
			scanner.Buffer(buf, 10*1024*1024)
			stepIdx := 0
			for scanner.Scan() {
				line := scanner.Bytes()
				stepIdx++
				if !re.Match(line) {
					continue
				}
				var rec struct {
					StepIndex int    `json:"step_index"`
					Type      string `json:"type"`
					Timestamp string `json:"timestamp"`
					CreatedAt string `json:"created_at"`
				}
				_ = json.Unmarshal(line, &rec)
				if !opts.IncludeSystem && IsClaudeSystemNoise(line, rec.Type) {
					continue
				}
				ts := rec.CreatedAt
				if ts == "" {
					ts = rec.Timestamp
				}
				idx := stepIdx
				if rec.StepIndex > 0 {
					idx = rec.StepIndex
				}
				hit := model.GrepHit{
					SessionID: fmt.Sprintf("%s:%s", filepath.Base(zPath), f.Name),
					Index:     idx,
					Timestamp: ts,
					Role:      rec.Type,
					Snippet:   CenteredSnippet(string(line), re, opts.ContextRunes),
				}
				_ = enc.Encode(hit)
			}
			rc.Close()
		}
	}
	return nil
}
