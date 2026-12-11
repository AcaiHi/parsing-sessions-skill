package model

import "time"

// SessionMeta 代表 scan 輸出的極簡階段摘要
type SessionMeta struct {
	ID           string    `json:"id"`
	Engine       string    `json:"engine"` // claude, antigravity, zip
	Start        time.Time `json:"start"`
	End          time.Time `json:"end"`
	Duration     string    `json:"duration"`
	MessageCount int       `json:"message_count"`
	FilesChanged int       `json:"files_changed"`
	Title        string    `json:"title"`
	Path         string    `json:"path"`
}

// Turn 代表標準化後的單一步驟/事件（用於 dump 串流）
type Turn struct {
	Index     int      `json:"index,omitempty"`
	Timestamp string   `json:"timestamp"`
	Role      string   `json:"role"` // "user", "assistant", "tool", "error"
	Content   string   `json:"content,omitempty"`
	Tools     []string `json:"tools,omitempty"`
	ToolArgs  []string `json:"tool_args,omitempty"`
	Files     []string `json:"files,omitempty"`
	IsError   bool     `json:"is_error,omitempty"`
	ErrorMsg  string   `json:"error_msg,omitempty"`
}

// DumpOptions 控制 dump 的過濾、切片與輸出精簡行為
type DumpOptions struct {
	UserOnly   bool
	ToolsOnly  bool
	ErrorsOnly bool
	WithArgs   bool
	Tail       int
	From       int
	To         int
	MaxChars   int
}

// GrepOptions 控制 grep 的雜訊過濾與摘要擷取行為
type GrepOptions struct {
	IncludeSystem bool
	ContextRunes  int
}

// GrepHit 代表 grep 搜尋匹配項
type GrepHit struct {
	SessionID string `json:"session_id"`
	Index     int    `json:"step_index"`
	Timestamp string `json:"timestamp"`
	Role      string `json:"role"`
	Snippet   string `json:"snippet"`
}
