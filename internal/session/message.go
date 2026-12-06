package session

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
)

type Session struct {
	ID                SessionID `json:"id"`
	ProjectID         string    `json:"projectId"`
	Directory         string    `json:"directory"`
	Title             string    `json:"title"`
	Model             string    `json:"model,omitempty"`
	SessionType       string    `json:"sessionType,omitempty"`
	Permission        string    `json:"permission,omitempty"`
	CompactionSummary string    `json:"compactionSummary,omitempty"`
	TaskSummary       string    `json:"taskSummary,omitempty"`
	MemoryTokensSaved int       `json:"memoryTokensSaved,omitempty"`
	CreatedAt         int64     `json:"createdAt"`
	UpdatedAt         int64     `json:"updatedAt"`
	// LastActivity 是会话最近活动时间（毫秒）：会话自身更新、最近消息创建
	// 与最近部件更新三者的最大值。非落库字段，由查询计算填充，用于会话列表
	// 按最近活动排序与历史归档判定。
	LastActivity int64 `json:"lastActivity,omitempty"`
}

type MessageRole string

const (
	RoleUser      MessageRole = "user"
	RoleAssistant MessageRole = "assistant"
)

type MessageInfo struct {
	ID        MessageID    `json:"id"`
	SessionID SessionID    `json:"sessionId"`
	Role      MessageRole  `json:"role"`
	Agent     string       `json:"agent,omitempty"`
	Model     string       `json:"model,omitempty"` // 实际使用的模型（用户可能在会话中切换模型）
	ParentID  *MessageID   `json:"parentId,omitempty"`
	Finish    *string      `json:"finish,omitempty"`
	Cost      float64      `json:"cost,omitempty"`
	Tokens    *TokenCounts `json:"tokens,omitempty"`
	Error     *string      `json:"error,omitempty"`
	CreatedAt int64        `json:"createdAt"`
	// Metadata 保存流式响应的诊断信息（StreamDiagnostics），便于事后排查
	// 「无回复/断流」类问题而无需抓包。普通消息可为空。
	Metadata *MessageMetadata `json:"metadata,omitempty"`
}

// MessageMetadata 是消息级诊断信息，与工具 part 的 metadata 无关。
type MessageMetadata struct {
	// StreamDiagnostics：本次模型响应的流统计，由 agent loop 从收到的
	// StreamEvent 计数得出。零值字段省略。
	Stream *StreamDiagnostics `json:"stream,omitempty"`
	// Internal 标记 loop 自己注入的消息（历史遗留：旧版任务结束标记补写提醒）。
	// 模型可见，但不作为用户输入开新 turn——它延续当前 turn，避免 turn 起点被
	// 重置后丢失整个任务上下文。当前版本已不再注入此类消息，字段保留兼容旧数据。
	Internal bool `json:"internal,omitempty"`
}

// StreamDiagnostics 描述一次流式响应的事件分布，用于事后定位网关缺陷：
// finish 有值 + error 空 + text/reasoning 为 0 即「无回复」特征；
// sawDone=false 且 finish 缺失即「断流伪 stop」特征。
type StreamDiagnostics struct {
	Events     int    `json:"events,omitempty"`      // 收到的流事件总数
	TextChars  int    `json:"textChars,omitempty"`   // 正文累计字符数
	ReasonChar int    `json:"reasonChars,omitempty"` // 思考累计字符数
	ToolCalls  int    `json:"toolCalls,omitempty"`   // 工具调用数
	Errors     int    `json:"errors,omitempty"`      // EventError 数（重试前）
	Finish     string `json:"finish,omitempty"`      // 最终 finish_reason
	DurationMs int64  `json:"durationMs,omitempty"`  // 流耗时（毫秒）
}

type TokenCounts struct {
	Total      int `json:"total,omitempty"`
	Input      int `json:"input,omitempty"`
	Output     int `json:"output,omitempty"`
	Reasoning  int `json:"reasoning,omitempty"`
	CacheRead  int `json:"cacheRead,omitempty"`
	CacheWrite int `json:"cacheWrite,omitempty"`
}

type MessageWithParts struct {
	Info  MessageInfo `json:"info"`
	Parts []Part      `json:"parts"`
}

type PartType string

const (
	PartText      PartType = "text"
	PartTool      PartType = "tool"
	PartReasoning PartType = "reasoning"
	PartFile      PartType = "file"
)

type Part struct {
	ID        PartID          `json:"id"`
	MessageID MessageID       `json:"messageId"`
	SessionID SessionID       `json:"sessionId"`
	Type      PartType        `json:"type"`
	Data      json.RawMessage `json:"data"`
	CreatedAt int64           `json:"createdAt"`
	UpdatedAt int64           `json:"updatedAt"`
}

type TextPartData struct {
	Text string `json:"text"`
}

type ToolStatus string

const (
	ToolPending   ToolStatus = "pending"
	ToolRunning   ToolStatus = "running"
	ToolCompleted ToolStatus = "completed"
	ToolError     ToolStatus = "error"
)

type ToolPartData struct {
	Tool   string    `json:"tool"`
	CallID string    `json:"callId"`
	State  ToolState `json:"state"`
}

type ToolState struct {
	Status ToolStatus      `json:"status"`
	Input  json.RawMessage `json:"input"`
	Output *string         `json:"output,omitempty"`
	// OriginalOutput preserves the full tool output after Output is compressed for KV/token savings.
	OriginalOutput *string         `json:"originalOutput,omitempty"`
	Error          *string         `json:"error,omitempty"`
	Title          *string         `json:"title,omitempty"`
	Metadata       json.RawMessage `json:"metadata,omitempty"`
	Image          *ToolImage      `json:"image,omitempty"`
	Time           ToolTime        `json:"time"`
}

// ToolImage is an image produced by a tool, persisted so the model can be
// re-sent the image on history replay. Data is base64-encoded image bytes.
type ToolImage struct {
	MediaType string `json:"mediaType"`
	Data      string `json:"data"`
}

type ToolTime struct {
	Start int64 `json:"start,omitempty"`
	End   int64 `json:"end,omitempty"`
}

type FilePartData struct {
	FileName  string `json:"fileName"`
	MediaType string `json:"mediaType"`
	Data      string `json:"data"` // base64-encoded file bytes
	Size      int    `json:"size"`
}

// IsImage reports whether this file part carries an image the model can see.
func (f FilePartData) IsImage() bool {
	return strings.HasPrefix(f.MediaType, "image/") && f.Data != ""
}

type ReasoningPartData struct {
	Text string `json:"text"`
}

func Now() int64 {
	return time.Now().UnixMilli()
}

// PartUpdatedEvent is published via bus when a part's state changes.
// When FullPart is non-nil, the frontend can apply the update directly
// without an extra HTTP round-trip. When FullPart is nil, the frontend
// should fall back to fetching the message via REST API.
type PartUpdatedEvent struct {
	MessageID string `json:"messageId"`
	SessionID string `json:"sessionId"`
	PartID    string `json:"partId"`
	// FullPart is set only for tool-part state transitions (pending→running→completed/error).
	// It carries the complete Part object so the frontend can update immediately.
	FullPart *Part `json:"part,omitempty"`
}

// CreateUserMessage creates a user message carrying inline attachments (e.g.
// images) and/or text as ONE message. File parts come first so the attachment
// renders above the text; the text part is omitted when the content is empty
// and the message already carries attachments. Shared by prompt submission and
// queue mid-run injection so both emit an identical message layout.
func (s *Store) CreateUserMessage(sessionID SessionID, agentName, content string, files []FilePartData) (*MessageWithParts, error) {
	msg := &MessageInfo{
		ID:        NewMessageID(),
		SessionID: sessionID,
		Role:      RoleUser,
		Agent:     agentName,
		CreatedAt: Now(),
	}
	if err := s.CreateMessage(msg); err != nil {
		return nil, err
	}
	now := Now()
	mwp := &MessageWithParts{Info: *msg}
	addedFiles := 0
	for _, f := range files {
		if strings.TrimSpace(f.Data) == "" {
			continue
		}
		fd := f
		if fd.Size == 0 {
			if decoded, err := base64.StdEncoding.DecodeString(fd.Data); err == nil {
				fd.Size = len(decoded)
			}
		}
		fileData, _ := json.Marshal(fd)
		filePart := &Part{
			ID:        NewPartID(),
			MessageID: msg.ID,
			SessionID: sessionID,
			Type:      PartFile,
			Data:      fileData,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := s.CreatePart(filePart); err != nil {
			return nil, err
		}
		addedFiles++
		mwp.Parts = append(mwp.Parts, *filePart)
	}
	// Text part — omitted when empty and the message already carries attachments.
	if strings.TrimSpace(content) != "" || addedFiles == 0 {
		textData, _ := json.Marshal(TextPartData{Text: content})
		textPart := &Part{
			ID:        NewPartID(),
			MessageID: msg.ID,
			SessionID: sessionID,
			Type:      PartText,
			Data:      textData,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := s.CreatePart(textPart); err != nil {
			return nil, err
		}
		mwp.Parts = append(mwp.Parts, *textPart)
	}
	return mwp, nil
}
