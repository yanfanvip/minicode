package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/tool"
)

// Task-resume injection block title in L1 context.
const taskResumeBlockTitle = "## 上一轮中断任务续接"

// maxFinishNudges bounds the end-marker nudges injected per run: a model that
// keeps stopping without writing the marker cannot be looped forever. After
// exhaustion the run is closed unfinished and the next run resumes the work.
const maxFinishNudges = 2

// isTaskSessionType reports whether the session type participates in task-run
// tracking and resume (same filter as GetRecentTaskSummaries: note/index/
// search/callgraph are internal helper sessions, not user tasks).
func isTaskSessionType(sessionType string) bool {
	switch sessionType {
	case "note", "index", "search", "callgraph":
		return false
	}
	return true
}

// isInternalMessage reports whether the message was injected by the loop
// itself (e.g. the finish-marker nudge) rather than typed by the user. Such
// messages must never start a turn — they extend the current one.
func isInternalMessage(m *session.MessageWithParts) bool {
	return m != nil && m.Info.Metadata != nil && m.Info.Metadata.Internal
}

// isTurnEndAt reports whether the turn ends at message index i. A turn-end
// assistant followed immediately by a loop-injected internal message has not
// really ended: the nudge extends the same turn (asking the model to write the
// finish marker or continue the task), and the turn start must stay at the
// original task so the request keeps its context.
func isTurnEndAt(messages []*session.MessageWithParts, i int) bool {
	if i < 0 || i >= len(messages) || !isTurnEndAssistantMessage(messages[i]) {
		return false
	}
	if i+1 < len(messages) && isInternalMessage(messages[i+1]) {
		return false
	}
	return true
}

// messagesFromRun returns the messages of one task run: from the run's start
// message (inclusive) up to its end message (inclusive when set), or to the
// session tail when the run never recorded an end (crash / early stop).
func messagesFromRun(store *session.Store, run *session.TaskRun) []*session.MessageWithParts {
	if store == nil || run == nil {
		return nil
	}
	all, err := store.GetMessages(run.SessionID, "", 1000)
	if err != nil {
		slog.Warn("task resume: load messages failed", "session", string(run.SessionID), "err", err)
		return nil
	}
	start := 0
	for i, m := range all {
		if string(m.Info.ID) == run.StartMessageID {
			start = i
			break
		}
	}
	end := len(all)
	if run.EndMessageID != "" {
		for i := start; i < len(all); i++ {
			if string(all[i].Info.ID) == run.EndMessageID {
				end = i + 1
				break
			}
		}
	}
	if start >= end {
		return nil
	}
	return all[start:end]
}

// resumeInterruptedRuns detects unfinished runs — same-session previous turn
// and prior sessions in the same directory — and returns an L1 block that
// chains their work into the current run. Each run's context is summarized
// once (cached in task_run.summary); runs older than the 3-day resume window
// never reach here (filtered at the store layer).
func (lr *LoopRunner) resumeInterruptedRuns(
	ctx context.Context,
	p provider.Provider,
	modelID string,
	sessionID session.SessionID,
	dataDir string,
	currentRunID string,
) string {
	st := lr.storeOf(ctx)
	if st == nil {
		return ""
	}
	var sb strings.Builder
	appendRun := func(run *session.TaskRun, title string) {
		if run == nil {
			return
		}
		summary := strings.TrimSpace(run.Summary)
		if summary == "" {
			msgs := messagesFromRun(st, run)
			if len(msgs) == 0 {
				return
			}
			sum, err := lr.summarizeInterruptedRun(ctx, p, modelID, msgs)
			if err != nil || strings.TrimSpace(sum) == "" {
				if err != nil {
					slog.Warn("task resume: summarize failed", "run", run.ID, "err", err)
				}
				return
			}
			summary = strings.TrimSpace(sum)
			if werr := st.SaveTaskRunSummary(run.ID, summary); werr != nil {
				slog.Warn("task resume: cache summary failed", "run", run.ID, "err", werr)
			}
		}
		if title != "" {
			sb.WriteString(fmt.Sprintf("### %s\n%s\n\n", title, summary))
		} else {
			sb.WriteString(summary + "\n\n")
		}
	}

	// Same-session previous turn (interrupted mid-task).
	if prev, err := st.GetPreviousUnfinishedTaskRun(sessionID, currentRunID); err == nil {
		appendRun(prev, "")
	}
	// Prior session in the same directory (task cut short there).
	if cross, err := st.GetUnfinishedTaskRunInDir(dataDir, sessionID); err == nil && cross != nil {
		appendRun(&cross.TaskRun, cross.SessionTitle)
	}

	text := strings.TrimSpace(sb.String())
	if text == "" {
		return ""
	}
	return fmt.Sprintf("%s\n\n上一轮任务未正常结束（未写任务结束标记）。以上是中断处的上下文总结，请从中断处继续完成工作。", text)
}

// maybeNudgeFinishMarker refuses to let a task turn end without its end
// marker: when the run is still open (the model stopped without calling
// task_summary(action=finish) — exactly the early-stop failure mode), an
// internal nudge message is injected and the loop continues. Bounded by
// maxFinishNudges; after exhaustion the caller exits normally and the run is
// closed unfinished for the next run to resume.
func (lr *LoopRunner) maybeNudgeFinishMarker(ctx context.Context, sessionID session.SessionID, run *session.TaskRun, nudges *int) bool {
	if run == nil || nudges == nil || *nudges >= maxFinishNudges {
		return false
	}
	// Only nudge when the model can actually respond: the agent must expose
	// the task_summary tool, or the reminder just burns model calls.
	toolsReg := lr.toolsOf(ctx)
	if toolsReg == nil {
		toolsReg = lr.Tools
	}
	if toolsReg == nil || tool.ResolveFromRegistries("task_summary", toolsReg, lr.Tools) == nil {
		return false
	}
	st := lr.storeOf(ctx)
	if st == nil {
		return false
	}
	cur, err := st.GetTaskRun(run.ID)
	if err != nil || cur == nil || cur.Status == session.TaskRunDone {
		return false // marker already written (or unknown) — end normally
	}
	*nudges++
	if ierr := lr.injectFinishNudge(ctx, sessionID, *nudges); ierr != nil {
		slog.Warn("inject finish nudge failed", "session", string(sessionID), "err", ierr)
		*nudges-- // don't burn the budget on injection failures
		return false
	}
	return true
}

// injectFinishNudge creates an internal user message asking the model to write
// the task end marker (or continue the work if it is not finished). The message
// is marked Internal so it never starts a new turn — it extends the current
// one, keeping the task context in the request.
func (lr *LoopRunner) injectFinishNudge(ctx context.Context, sessionID session.SessionID, attempt int) error {
	st := lr.storeOf(ctx)
	if st == nil {
		return fmt.Errorf("session store unavailable")
	}
	msg := &session.MessageInfo{
		ID:        session.NewMessageID(),
		SessionID: sessionID,
		Role:      session.RoleUser,
		CreatedAt: session.Now(),
		Metadata:  &session.MessageMetadata{Internal: true},
	}
	if err := st.CreateMessage(msg); err != nil {
		return err
	}
	text := "⚠️ 任务结束标记缺失（第 " + fmt.Sprint(attempt) + " 次提醒）。若任务已完成：必须调用一次 task_summary(action=finish) 写入结束标记后再结束回复；" +
		"若任务尚未完成：请继续执行剩余工作，不要提前结束。"
	data, _ := json.Marshal(session.TextPartData{Text: text})
	part := &session.Part{
		ID:        session.NewPartID(),
		MessageID: msg.ID,
		SessionID: sessionID,
		Type:      session.PartText,
		Data:      data,
		CreatedAt: session.Now(),
		UpdatedAt: session.Now(),
	}
	if err := st.CreatePart(part); err != nil {
		return err
	}
	mwp := &session.MessageWithParts{Info: *msg, Parts: []session.Part{*part}}
	lr.Bus.Publish("message.updated", mwp)
	slog.Info("task finish marker nudge injected", "session", string(sessionID), "attempt", attempt)
	return nil
}

// summarizeInterruptedRun summarizes one interrupted run's messages with the
// summarizer model (settings pick wins, else the heuristic; falls back to the
// session model) so the next run can continue the work from the cut point.
func (lr *LoopRunner) summarizeInterruptedRun(
	ctx context.Context,
	p provider.Provider,
	chatModelID string,
	msgs []*session.MessageWithParts,
) (string, error) {
	if p == nil {
		return "", fmt.Errorf("no provider")
	}
	history := renderMessagesForSummary(convertMessages(msgs, messageConvertOpts{}))
	if strings.TrimSpace(history) == "" {
		return "", fmt.Errorf("empty history")
	}
	summaryModel := lr.summarizerModelOverride()
	if summaryModel == "" {
		summaryModel = selectSummarizerModel(p.ID(), chatModelID)
	}
	summaryProvider := p
	if summaryModel != chatModelID {
		if lr.Registry == nil {
			summaryModel = chatModelID
		} else if sp := lr.Registry.ResolveProvider(summaryModel); sp != nil {
			summaryProvider = sp
		} else {
			summaryModel = chatModelID
		}
	}

	const maxHistoryChars = 24000
	if len(history) > maxHistoryChars {
		history = history[:maxHistoryChars] + "\n...(更早内容已截断)"
	}
	prompt := fmt.Sprintf(
		"以下是一个被中断的任务执行过程（任务未正常结束）。请总结归纳：原始任务目标、已完成的工作（含文件路径、函数名等具体细节）、"+
			"做到一半被打断的位置、剩余未完成的工作、关键决策与注意事项。总结将用于让下一个任务从中断处继续，请确保"+
			"剩余工作和断点清晰可执行。用简体中文，不超过 500 字。\n\n%s", history)
	promptJSON, _ := json.Marshal(prompt)

	sumCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	req := provider.StreamRequest{
		Model: summaryModel,
		BaseSystem: "你是一个精确的任务中断上下文总结生成器。输出简洁、可执行的要点总结，" +
			"重点是断点位置与剩余工作。使用简体中文撰写。",
		Messages: []provider.ModelMessage{
			{Role: "user", Content: promptJSON},
		},
		Abort: sumCtx,
	}
	ch, err := summaryProvider.StreamChat(sumCtx, req)
	if err != nil {
		return "", err
	}
	var summary strings.Builder
	for evt := range ch {
		switch evt.Type {
		case provider.EventTextDelta:
			summary.WriteString(evt.Text)
		case provider.EventError:
			return "", fmt.Errorf("%s", evt.Error)
		}
	}
	return summary.String(), nil
}
