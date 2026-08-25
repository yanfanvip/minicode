package terminal

import "encoding/json"

// Client message types (JSON text frames).
const (
	MsgResize = "resize"
	MsgPing   = "ping"
)

type ResizeMessage struct {
	Type string `json:"type"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

type PingMessage struct {
	Type string `json:"type"`
}

// Server message types (JSON text frames).
const (
	MsgExit      = "exit"
	MsgError     = "error"
	MsgPong      = "pong"
	MsgConnected = "connected"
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

func EncodeConnected(sessionID string) []byte {
	b, _ := json.Marshal(ConnectedMessage{
		Type:      MsgConnected,
		SessionID: sessionID,
	})
	return b
}
