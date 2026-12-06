package id

import (
	"math/rand"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"
)

var (
	// monotonic entropy keeps ULIDs strictly increasing within the same
	// millisecond. History is ordered by message id (see Store.GetMessages),
	// so a purely random entropy source lets a tool-result message created in
	// the same millisecond as its assistant tool_calls message sort BEFORE it
	// — producing an invalid conversation order that strict providers reject.
	entropy = ulid.Monotonic(rand.New(rand.NewSource(time.Now().UnixNano())), 0)
	mu      sync.Mutex
)

type SessionID string
type MessageID string
type PartID string
type PermissionID string
type PlanID string
type TaskID string
type CompactionEventID string
type PromptQueueID string

func NewSessionID() SessionID {
	return SessionID("ses_" + newULID())
}

func NewMessageID() MessageID {
	return MessageID("msg_" + newULID())
}

func NewPartID() PartID {
	return PartID("prt_" + newULID())
}

func NewPermissionID() PermissionID {
	return PermissionID("prm_" + newULID())
}

func NewPlanID() PlanID {
	return PlanID("pln_" + newULID())
}

func NewTaskID() TaskID {
	return TaskID("tsk_" + newULID())
}

func NewCompactionEventID() CompactionEventID {
	return CompactionEventID("cmp_" + newULID())
}

func NewPromptQueueID() PromptQueueID {
	return PromptQueueID("pqi_" + newULID())
}

func NewSessionItemID() string {
	return "itm_" + newULID()
}

func NewTaskRunID() string {
	return "trn_" + newULID()
}

func NewNoteID() string {
	return "nte_" + newULID()
}

func NewNoteVersionID() string {
	return "ntv_" + newULID()
}

func newULID() string {
	mu.Lock()
	defer mu.Unlock()
	return ulid.MustNew(ulid.Timestamp(time.Now()), entropy).String()
}
