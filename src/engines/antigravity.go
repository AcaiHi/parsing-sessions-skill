package engines

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"parsing-sessions/model"
)

type AntigravityEngine struct {
	BrainDirs []string
}

func (a *AntigravityEngine) Scan(limit int, since time.Time) ([]model.SessionMeta, error) {
	var results []model.SessionMeta
	seen := make(map[string]bool)

	for _, bDir := range a.BrainDirs {
		if _, err := os.Stat(bDir); os.IsNotExist(err) {
			continue
		}
		entries, err := os.ReadDir(bDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			sid := e.Name()
			if seen[sid] {
				continue
			}
			tPath := filepath.Join(bDir, sid, ".system_generated", "logs", "transcript.jsonl")
			info, err := os.Stat(tPath)
			if os.IsNotExist(err) {
				continue
			}
			if !since.IsZero() && info.ModTime().Before(since) {
				continue
			}

			meta := scanAgyTranscript(tPath, sid)
			if meta != nil {
				if meta.MessageCount <= 1 && (strings.Contains(meta.Title, "你是專案記憶系統") || strings.Contains(meta.Title, "你是程式碼註解審查員")) {
					continue
				}
				seen[sid] = true
				results = append(results, *meta)
			}
		}
	}

	sort.Slice(results, func(i, j int) bool {
		ti, tj := results[i].End, results[j].End
		if ti.IsZero() {
			ti = results[i].Start
		}
		if tj.IsZero() {
			tj = results[j].Start
		}
		return ti.After(tj)
	})
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

func scanAgyTranscript(path, fullID string) *model.SessionMeta {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()

	var firstTs, lastTs time.Time
	var firstPrompt string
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
			StepIndex int    `json:"step_index"`
			Source    string `json:"source"`
			Type      string `json:"type"`
			CreatedAt string `json:"created_at"`
			Content   string `json:"content"`
			ToolCalls []struct {
				Name string                 `json:"name"`
				Args map[string]interface{} `json:"args"`
			} `json:"tool_calls"`
		}
		if err := json.Unmarshal(line, &r); err != nil {
			continue
		}

		if r.CreatedAt != "" {
			t, err := time.Parse(time.RFC3339, r.CreatedAt)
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
	}

	displayTitle := FormatTitle(firstPrompt, 57)
	sid := NormalizeSID(fullID)

	return &model.SessionMeta{
		ID:           sid,
		Engine:       "antigravity",
		Start:        firstTs,
		End:          lastTs,
		Duration:     FormatDuration(lastTs.Sub(firstTs)),
		MessageCount: msgCount,
		FilesChanged: len(filesTouched),
		Title:        displayTitle,
		Path:         filepath.ToSlash(path),
	}
}

func (a *AntigravityEngine) Dump(target string, userOnly, toolsOnly, errorsOnly bool, w io.Writer) error {
	return a.DumpWithOptions(target, model.DumpOptions{
		UserOnly:   userOnly,
		ToolsOnly:  toolsOnly,
		ErrorsOnly: errorsOnly,
	}, w)
}

func (a *AntigravityEngine) DumpWithOptions(target string, opts model.DumpOptions, w io.Writer) error {
	file, err := os.Open(target)
	if err != nil {
		return err
	}
	defer file.Close()
	return DumpAgyStreamWithOptions(file, opts, w)
}

func DumpAgyStream(r io.Reader, userOnly, toolsOnly, errorsOnly bool, w io.Writer) error {
	return DumpAgyStreamWithOptions(r, model.DumpOptions{
		UserOnly:   userOnly,
		ToolsOnly:  toolsOnly,
		ErrorsOnly: errorsOnly,
	}, w)
}

func DumpAgyStreamWithOptions(r io.Reader, opts model.DumpOptions, w io.Writer) error {
	scanner := bufio.NewScanner(r)
	buf := make([]byte, 1024*1024)
	scanner.Buffer(buf, 10*1024*1024)

	emitter := newTurnEmitter(opts, w)
	defer emitter.Flush()

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var r struct {
			StepIndex int    `json:"step_index"`
			Source    string `json:"source"`
			Type      string `json:"type"`
			Status    string `json:"status"`
			CreatedAt string `json:"created_at"`
			Content   string `json:"content"`
			Thinking  string `json:"thinking"`
			ToolCalls []struct {
				Name string                 `json:"name"`
				Args map[string]interface{} `json:"args"`
			} `json:"tool_calls"`
		}
		if err := json.Unmarshal(line, &r); err != nil {
			continue
		}

		if r.Type == "USER_INPUT" {
			prompt := CleanUserPrompt(r.Content)
			if prompt == "" || opts.ToolsOnly || opts.ErrorsOnly {
				continue
			}
			turn := model.Turn{
				Index:     r.StepIndex,
				Timestamp: r.CreatedAt,
				Role:      "user",
				Content:   prompt,
			}
			emitter.Emit(turn)
		} else if r.Type == "PLANNER_RESPONSE" || len(r.ToolCalls) > 0 {
			if opts.UserOnly {
				continue
			}
			var toolNames []string
			var toolArgs []string
			var files []string
			for _, tc := range r.ToolCalls {
				toolNames = append(toolNames, tc.Name)
				if opts.WithArgs {
					toolArgs = append(toolArgs, FormatToolCallSummary(tc.Name, tc.Args))
				}
				if editTools[tc.Name] {
					for _, key := range []string{"Path", "path", "file_path"} {
						if fp, ok := tc.Args[key].(string); ok && fp != "" {
							if cleaned := CleanArgPath(fp); cleaned != "" {
								files = append(files, cleaned)
							}
							break
						}
					}
				}
			}

			isErr := r.Status == "ERROR"
			if (opts.ToolsOnly && len(toolNames) == 0) || (opts.ErrorsOnly && !isErr) {
				continue
			}

			role := "assistant"
			if len(toolNames) > 0 && r.Content == "" {
				role = "tool"
			}
			turn := model.Turn{
				Index:     r.StepIndex,
				Timestamp: r.CreatedAt,
				Role:      role,
				Content:   r.Content,
				Tools:     toolNames,
				ToolArgs:  toolArgs,
				Files:     files,
				IsError:   isErr,
			}
			emitter.Emit(turn)
		} else if r.Status == "ERROR" && opts.ErrorsOnly {
			turn := model.Turn{
				Index:     r.StepIndex,
				Timestamp: r.CreatedAt,
				Role:      "error",
				ErrorMsg:  r.Content,
				IsError:   true,
			}
			emitter.Emit(turn)
		}
	}
	return nil
}

func (a *AntigravityEngine) Grep(pattern string, target string, re *regexp.Regexp, w io.Writer) error {
	return a.GrepWithOptions(pattern, target, re, model.GrepOptions{}, w)
}

func (a *AntigravityEngine) GrepWithOptions(pattern string, target string, re *regexp.Regexp, opts model.GrepOptions, w io.Writer) error {
	file, err := os.Open(target)
	if err != nil {
		return err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	buf := make([]byte, 1024*1024)
	scanner.Buffer(buf, 10*1024*1024)

	enc := json.NewEncoder(w)
	sid := NormalizeSID(filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(target)))))

	for scanner.Scan() {
		line := scanner.Bytes()
		if re.Match(line) {
			var r struct {
				StepIndex int    `json:"step_index"`
				Type      string `json:"type"`
				CreatedAt string `json:"created_at"`
			}
			_ = json.Unmarshal(line, &r)
			hit := model.GrepHit{
				SessionID: sid,
				Index:     r.StepIndex,
				Timestamp: r.CreatedAt,
				Role:      r.Type,
				Snippet:   CenteredSnippet(string(line), re, opts.ContextRunes),
			}
			_ = enc.Encode(hit)
		}
	}
	return nil
}
