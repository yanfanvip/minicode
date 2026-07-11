package session

// MessagePage is the HTTP/UI pagination envelope.
// Items are always sorted by id ascending.
type MessagePage struct {
	Items        []*MessageWithParts `json:"items"`
	HasMoreOlder bool                `json:"hasMoreOlder"`
	HasMoreNewer bool                `json:"hasMoreNewer"`
}
