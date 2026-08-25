package terminal

import "encoding/json"

// Client message types (JSON text frames).
const (
	MsgResize  = "resize"
	MsgPing    = "ping"
	MsgHistory = "history"
)

type ResizeMessage struct {
	Type string `json:"type"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

type PingMessage struct {
	Type string `json:"type"`
}

type HistoryMessage struct {
	Type      string `json:"type"`
	Direction string `json:"direction"` // "prev" or "next"
}

// Server message types (JSON text frames).
const (
	MsgExit       = "exit"
	MsgError      = "error"
	MsgPong       = "pong"
	MsgHistoryRes = "history_res"
	MsgConnected  = "connected"
)

type ExitMessage struct {
	Type string `json:"type"`
	Code int    `json:"code"`
}

type ErrorMessage struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type PongMessage struct {
	Type string `json:"type"`
}

type HistoryResMessage struct {
	Type    string `json:"type"`
	Entry   string `json:"entry"`   // current history entry
	HasPrev bool   `json:"hasPrev"` // more entries before this
	HasNext bool   `json:"hasNext"` // more entries after this
}

type ConnectedMessage struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionId"`
}

func ParseResize(data []byte) (ResizeMessage, error) {
	var msg ResizeMessage
	err := json.Unmarshal(data, &msg)
	return msg, err
}

func ParsePing(data []byte) (PingMessage, error) {
	var msg PingMessage
	err := json.Unmarshal(data, &msg)
	return msg, err
}

func ParseHistory(data []byte) (HistoryMessage, error) {
	var msg HistoryMessage
	err := json.Unmarshal(data, &msg)
	return msg, err
}

func EncodeExit(code int) []byte {
	b, _ := json.Marshal(ExitMessage{Type: MsgExit, Code: code})
	return b
}

func EncodeError(message string) []byte {
	b, _ := json.Marshal(ErrorMessage{Type: MsgError, Message: message})
	return b
}

func EncodePong() []byte {
	b, _ := json.Marshal(PongMessage{Type: MsgPong})
	return b
}

func EncodeHistoryRes(entry string, hasPrev, hasNext bool) []byte {
	b, _ := json.Marshal(HistoryResMessage{
		Type:    MsgHistoryRes,
		Entry:   entry,
		HasPrev: hasPrev,
		HasNext: hasNext,
	})
	return b
}

func EncodeConnected(sessionID string) []byte {
	b, _ := json.Marshal(ConnectedMessage{
		Type:      MsgConnected,
		SessionID: sessionID,
	})
	return b
}
