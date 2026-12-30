package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/prasenjeet-symon/minicode/internal/askuser"
	"github.com/prasenjeet-symon/minicode/internal/bus"
	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/debuglog"
	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/id"
	"github.com/prasenjeet-symon/minicode/internal/imageutil"
	"github.com/prasenjeet-symon/minicode/internal/mcp"
	"github.com/prasenjeet-symon/minicode/internal/memory"
	"github.com/prasenjeet-symon/minicode/internal/note"
	"github.com/prasenjeet-symon/minicode/internal/orient"
	"github.com/prasenjeet-symon/minicode/internal/paths"
	"github.com/prasenjeet-symon/minicode/internal/plan"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/semantic"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/skills"
	"github.com/prasenjeet-symon/minicode/internal/tool"
)

// LoopRunner orchestrates the agent loop for a session.
type LoopRunner struct {
	Store             *session.Store
	Bus               *bus.Bus
	Registry          *provider.Registry
	DefaultProvider   provider.Provider
	Tools             *tool.Registry
	Dir               string
	MaxSteps          int
	Memory            *memory.Memory
	MCP               mcp.MetaProvider // legacy fallback; prefer MCPFor
	MCPFor            func(ctx context.Context, directory string) mcp.MetaProvider
	StoreFor          func(directory string) *session.Store
	NoteStoreFor      func(directory string) *note.Store
	MemoryFor         func(directory string) *memory.Memory
	ToolsFor          func(directory string) *tool.Registry
	PlanStoreFor      func(directory string) *plan.Store
	PlanSyncFor       func(directory string, p *plan.Plan)
	CallgraphStoreFor func(directory string) *callgraph.Store
	SemanticFor       func(directory string) *semantic.Service
	DocindexStoreFor  func(directory string) *docindex.Store
	NoteStore         *note.Store
	CallGraphEnabled  bool
	// GlobalDB is the process-wide DB (model preferences, provider config). Optional.
	GlobalDB *db.DB
	// compositions caches the last per-session context composition snapshot
	// (process-local debug aid for the disclosure panel). Pointer, not a value:
	// LoopRunner is copied by value for short-lived child loops (search
	// sessions), and copying a sync.Map trips go vet's copylocks check. Shared
	// by design so child loops publish into the same cache.
	compositions *sync.Map
	// AskUser manages mid-loop user decisions for the ask_user tool.
	AskUser *askuser.Manager
	// ToolCalls tracks in-flight tool calls (callID -> cancel) so a single call
	// can be cancelled via the tool-cancel API without aborting the loop. Optional.
	ToolCalls *tool.CallCanceler
	// RefreshWorkspace updates the workspace's lastAccess timestamp to prevent
	// the idle reaper from closing the handle while the loop is running.
	// Called once per loop iteration; nil means no-op.
	RefreshWorkspace func(directory string)
	// DebugLogger is set per-session when /debug mode is active.
	// When non-nil, the loop logs LLM requests, responses, tool calls and timing.
	// Protected by DebugMu to avoid data races with concurrent startSessionLoopWithDebug calls.
	DebugLogger *debuglog.Logger
	DebugMu     *sync.Mutex `json:"-"`
}

// RunLoop executes the core agent loop: prompt -> stream -> tools -> loop back.
// reasoningMode is ephemeral (none|low|medium|high); empty means provider default.
func (lr *LoopRunner) RunLoop(ctx context.Context, sessionID session.SessionID, agentName string, viewportWidth int, viewportHeight int, reasoningMode string) error {
	agent := GetAgent(agentName)
	// Read MaxSteps into a local; never mutate the shared LoopRunner field.
	maxSteps := lr.MaxSteps
	if maxSteps == 0 {
		maxSteps = 1000
	}

	// Resolve workspace-scoped stores. Server mode leaves LoopRunner.Store nil and
	// uses StoreFor; callers should pass WithWorkspace(ctx, workDir) when known.
	workDir := lr.Dir

	// Always notify the frontend when the loop exits, regardless of reason.
	// Without this, any early return (DB error, stream error, panic recovery)
	// leaves the client in a permanently-stuck loading state.
	exitReason := "error"
	doneSessionType := ""
	doneTitle := ""
	doneAgent := agentName
	defer func() {
		// Refresh title/type at exit so auto-named coding sessions notify with the final title.
		if st := lr.storeOf(ctx); st != nil {
			if s, err := st.Get(sessionID); err == nil && s != nil {
				doneSessionType = s.SessionType
				doneTitle = s.Title
			}
		}
		lr.Bus.Publish("loop.done", map[string]string{
			"sessionId":   string(sessionID),
			"reason":      exitReason,
			"directory":   workDir,
			"sessionType": doneSessionType,
			"title":       doneTitle,
			"agent":       doneAgent,
		})
	}()

	if _, ok := ctx.Value(loopScopeKey{}).(loopScope); !ok {
		ctx = lr.bindScope(ctx, workDir)
	}
	store := lr.storeOf(ctx)
	if store == nil {
		return fmt.Errorf("session store unavailable")
	}
	sess, err := store.Get(sessionID)
	if err != nil {
		return fmt.Errorf("get session: %w", err)
	}
	if sess == nil {
		return fmt.Errorf("session not found")
	}
	doneSessionType = sess.SessionType
	doneTitle = sess.Title

	// Session rows live in the project workspace DB (ProjectID). Directory may
	// point at a task git worktree for file tools — do not re-bind the session
	// store to Directory or Get() will miss the row.
	dataDir := workDir
	if sess.ProjectID != "" {
		dataDir = sess.ProjectID
	}
	if dataDir != workDir {
		ctx = lr.bindScope(ctx, dataDir)
	}
	if sess.Directory != "" {
		workDir = sess.Directory
	}

	// Warn if the agent name doesn't match the session type — catches accidental
	// mismatches at call sites (breakdown intentionally differs, so not a hard error).
	if sess != nil && sess.SessionType != "" && sess.SessionType != agentName {
		knownMismatch := agentName == "breakdown" && (sess.SessionType == "build" || sess.SessionType == "breakdown")
		if !knownMismatch {
			slog.Warn("agent/session type mismatch — possible call-site bug",
				"sessionType", sess.SessionType, "agentName", agentName, "session", sessionID)
		}
	}

	// Load AGENT.md and MEMORY.md from project workspace (.minicode/), not task worktrees.
	agentMDContent := LoadAgentMD(dataDir)
	memoryMDContent := LoadMemoryMD(dataDir)
	orientLite := orient.BuildLite(lr.collectOrientationInput(
		ctx, workDir, dataDir, string(sessionID), memoryMDContent,
		lr.docSearchAvailable(ctx),
		lr.memoryEmbedAvailable(ctx),
		"",
	))
	activeMCP := lr.resolveMCP(ctx, workDir)

	// For callgraph sessions: publish callgraph.built when the loop exits so the frontend refreshes.
	if sess != nil && sess.SessionType == "callgraph" {
		capturedSessionID := string(sessionID)
		defer func() {
			lr.Bus.Publish("callgraph.built", map[string]string{
				"sessionId": capturedSessionID,
				"reason":    exitReason,
			})
			slog.Info("callgraph build finished", "session", capturedSessionID, "reason", exitReason)
		}()
	}

	// For non-note/non-callgraph sessions: if the loop exits abnormally (not "stop")
	// and the agent never called the task_summary tool, write a brief failure summary
	// so future sessions can see what went wrong in their L1 context.
	{
		capturedSessionID := sessionID
		capturedSt := lr.storeOf(ctx)
		capturedSessType := sess.SessionType
		capturedTitle := sess.Title
		defer func() {
			if capturedSt == nil {
				return
			}
			// Skip non-task session types (same filter as GetRecentTaskSummaries).
			if capturedSessType == "note" || capturedSessType == "index" ||
				capturedSessType == "search" || capturedSessType == "callgraph" {
				return
			}
			if exitReason == "stop" {
				return // normal exit — agent had a chance to write summary
			}
			s, err := capturedSt.Get(capturedSessionID)
			if err != nil || s == nil || s.TaskSummary != "" {
				return // already has a summary (agent wrote it) or fetch error
			}
			fallback := fmt.Sprintf("[auto] 任务未完成（%s）。会话标题：%s", exitReason, capturedTitle)
			if wErr := capturedSt.UpdateTaskSummary(capturedSessionID, fallback); wErr != nil {
				slog.Warn("task_summary fallback: write failed", "session", string(capturedSessionID), "err", wErr)
			} else {
				slog.Info("task_summary fallback written", "session", string(capturedSessionID), "reason", exitReason)
			}
		}()
	}

	// For note sessions: save the final assistant message as note content when the loop exits.
	// This defer runs before the loop.done publish (LIFO) so the note is persisted before
	// the frontend is notified.
	if lr.noteStoreOf(ctx) != nil && sess != nil && sess.SessionType == "note" {
		capturedSessionID := string(sessionID)
		defer func() {
			msgs, err := lr.storeOf(ctx).GetMessages(sessionID, "", 1000)
			if err != nil {
				slog.Warn("note finalize: failed to load messages", "session", capturedSessionID, "err", err)
				return
			}
			var content string
			for i := len(msgs) - 1; i >= 0; i-- {
				if msgs[i].Info.Role != session.RoleAssistant {
					continue
				}
				for _, p := range msgs[i].Parts {
					if p.Type == session.PartText {
						var data session.TextPartData
						if json.Unmarshal(p.Data, &data) == nil && data.Text != "" {
							content = data.Text
						}
					}
				}
				if content != "" {
					break
				}
			}
			if err := lr.noteStoreOf(ctx).FinalizeBySession(capturedSessionID, content, exitReason); err != nil {
				slog.Warn("note finalize: failed to save note", "session", capturedSessionID, "err", err)
				return
			}
			lr.Bus.Publish("note.updated", map[string]string{"sessionId": capturedSessionID})
			slog.Info("note finalized", "session", capturedSessionID, "reason", exitReason)
		}()
	}

	mem := lr.memoryOf(ctx)
	memoryEnabled := mem != nil && mem.Enabled()

	var p provider.Provider
	var modelID string
	if sess != nil && sess.Model != "" {
		slog.Debug("resolving model for session", "session", sessionID, "requestedModel", sess.Model)
		p = lr.Registry.ResolveProvider(sess.Model)
		modelID = sess.Model
		if p != nil {
			slog.Debug("resolved provider for model", "session", sessionID, "model", sess.Model, "provider", p.ID())
		} else {
			slog.Warn("failed to resolve provider for model, using default", "session", sessionID, "model", sess.Model)
		}
	}
	if p == nil {
		slog.Debug("using default provider", "session", sessionID)
		// Prefer the registry's current default so credential changes applied at
		// runtime (onboarding/settings) take effect; fall back to the immutable
		// startup default only when no provider is configured at all.
		if dp := lr.Registry.Default(); dp != nil {
			p = dp
		} else {
			p = lr.DefaultProvider
		}
	}

	// Whether the active model accepts image input — passed to tools so they can
	// decide to return an image attachment instead of text.
	modelSupportsImages := lr.resolveImageSupport(ctx, p, modelID)

	// Restore compaction summary from a previous turn (persisted in the session row).
	// Applied on every step so all future LLM calls stay within the context window.
	compactionSummary := ""
	if sess != nil {
		compactionSummary = sess.CompactionSummary
	}

	slog.Debug("agent loop starting", "session", sessionID, "agent", agent.ID, "model", modelID)

	// Debug logger: copy from LoopRunner field into local+context and clear the field
	// so concurrent sessions don't race. Close at end of this loop.
	if lr.DebugMu != nil {
		lr.DebugMu.Lock()
	}
	dl := lr.DebugLogger
	lr.DebugLogger = nil
	if lr.DebugMu != nil {
		lr.DebugMu.Unlock()
	}
	if dl != nil {
		defer dl.Close()
		ctx = withDebugLogger(ctx, dl)
	}

	// Log the last user message as debug input
	if dl != nil && dl.Enabled() {
		if initMsgs, loadErr := lr.storeOf(ctx).GetMessages(sessionID, "", 1000); loadErr == nil {
			if lastUser := extractLastUserText(initMsgs); lastUser != "" {
				dl.LogUserInput(lastUser)
			}
		}
	}

	// Agentic memory: read graph context before the loop
	var memoryText string
	if memoryEnabled {
		graphText := mem.ReadMemory(ctx, string(sessionID))
		if graphText != "" {
			memoryText = graphText
		}

		messages, _ := lr.storeOf(ctx).GetMessages(sessionID, "", 1000)

		// Append the last non-tool assistant response so the LLM has continuity
		// without needing to recall it. Targeted recall for specific facts is done
		// on-demand via the memory_recall tool.
		const maxLastResponseChars = 2000 // L1 is sent every step; cap to avoid runaway L1 growth.
		if lastText := extractLastAssistantText(messages); lastText != "" {
			lastText = truncateText(lastText, maxLastResponseChars)
			if memoryText != "" {
				memoryText += "\n\n### Last Response\n" + lastText
			} else {
				memoryText = "### Last Response\n" + lastText
			}
		}

		// Append the last user question so the LLM keeps continuity on what the user
		// asked, even when a task was interrupted and only the assistant reply reached
		// the knowledge graph. Without this, a resumed turn sees "Last Response" but
		// no explicit "Last Question".
		if lastText := extractLastUserText(messages); lastText != "" {
			if memoryText != "" {
				memoryText += "\n\n### Last Question\n" + lastText
			} else {
				memoryText = "### Last Question\n" + lastText
			}

			// Persist the latest user question into the memory graph as a special
			// fact node (fixed key, no LLM call). This ensures RecallMemory can
			// also surface the last question via semantic search.
			mem.UpdateLastQuestion(ctx, string(sessionID), lastText)
		}

		// Calculate net token savings: without memory the full history is sent every turn,
		// so savings = all skipped history tokens minus the memory context injected.
		// Negative means memory adds overhead (normal on short sessions); positive means savings.
		// Skip if memoryText is only whitespace (would be overhead with no context benefit).
		if strings.TrimSpace(memoryText) != "" && len(messages) > 1 {
			lastUserIdx := -1
			for i := len(messages) - 1; i >= 0; i-- {
				if messages[i].Info.Role == session.RoleUser {
					for _, p := range messages[i].Parts {
						if p.Type == session.PartText {
							lastUserIdx = i
							break
						}
					}
					if lastUserIdx >= 0 {
						break
					}
				}
			}
			if lastUserIdx > 0 {
				var skippedChars int
				for _, msg := range messages[:lastUserIdx] {
					for _, p := range msg.Parts {
						skippedChars += len(p.Data)
					}
				}
				// 1 token ≈ 4 chars. Net = history avoided − memory injected.
				netSaved := (skippedChars - len(memoryText)) / 4
				lr.Bus.Publish("memory.savings", map[string]any{
					"sessionId":   string(sessionID),
					"savedTokens": netSaved,
				})
				if err := lr.storeOf(ctx).UpdateMemoryTokensSaved(sessionID, netSaved); err != nil {
					slog.Warn("persist memory tokens saved", "err", err)
				}
			}
		}
	}

	// Task-run tracking: one run row per loop run (turn). The run is only a
	// record of the work — no completion marker is required; the row count is
	// what tells a conversation's first turn (the one that carries the
	// previous-session summary) apart from later turns.
	var currentTaskRun *session.TaskRun
	if isTaskSessionType(sess.SessionType) {
		startMsgID := ""
		if msgs, merr := lr.storeOf(ctx).GetMessages(sessionID, "", 1000); merr == nil {
			if idx := findTurnStartIndex(msgs); idx >= 0 {
				startMsgID = string(msgs[idx].Info.ID)
			}
		}
		if run, rerr := lr.storeOf(ctx).CreateTaskRun(sessionID, startMsgID); rerr == nil {
			currentTaskRun = run
			defer func() {
				if _, cerr := lr.storeOf(ctx).CloseTaskRun(run.ID, ""); cerr != nil {
					slog.Warn("close task run failed", "session", string(sessionID), "err", cerr)
				}
				// Turn ended: build the handoff digest in the background so the
				// next conversation's first turn can carry it over with a single
				// DB read (no summarizer call blocking that turn).
				lr.scheduleHandoffSummary(ctx, p, modelID, sessionID)
			}()
		} else {
			slog.Warn("create task run failed", "session", string(sessionID), "err", rerr)
		}
	}

	// History disclosure settings (global): carryHistory gates all
	// cross-session/cross-turn historical injection (task summaries, open
	// items, fallback history); the threshold tunes task-summary relevance.
	historyCfg := session.DefaultHistoryConfig()
	if lr.GlobalDB != nil {
		if cfg, err := session.GetHistoryConfig(lr.GlobalDB); err == nil && cfg != nil {
			historyCfg = cfg
		}
	}

	// Inject recent task summaries from previous sessions into L1 context.
	// Reads session.task_summary written by agents via the task_summary tool
	// so the model knows what was accomplished in recent sessions. Summaries
	// are relevance-ranked against the current question — unrelated task
	// context is dropped instead of being injected as noise.
	var recentTaskSummariesText string
	if historyCfg.CarryHistory {
		st := lr.storeOf(ctx)
		if st != nil {
			if recents, err := st.GetRecentTaskSummaries(dataDir, sessionID, taskSummaryCandidates); err == nil && len(recents) > 0 {
				query := ""
				if msgs, merr := st.GetMessages(sessionID, "", 1000); merr == nil {
					query = currentTaskSummaryQuery(msgs)
				}
				selected := selectRelevantTaskSummaries(ctx, taskSummaryEmbedder(), query, recents, historyCfg.TaskSummaryThreshold)
				var sb strings.Builder
				for _, r := range selected {
					sb.WriteString(fmt.Sprintf("### %s\n%s\n\n", r.Title, r.TaskSummary))
				}
				recentTaskSummariesText = truncateText(strings.TrimSpace(sb.String()), 1500)
			}
		}
	}

	// Open session items (issues/todos/info recorded via task_summary) and the
	// session's own progress are re-read on every step below: a step that
	// records a TODO or marks one done must see the change immediately, since a
	// long turn runs many steps before the next user message rescues the list.
	// Last successfully rendered values are kept across steps so a transient DB
	// error never makes the checklist vanish from the model's view.
	var openItems []*session.OpenItem
	var currentProgressText string

	// Previous-session summary: a new conversation's first turn carries a
	// digest (≤4K tokens, key points only — never the raw messages) of the
	// last conversation in the same directory. Sessions idle longer than 3
	// days are skipped (store layer).
	var previousSessionText string
	if historyCfg.CarryHistory && currentTaskRun != nil {
		if n, cerr := lr.storeOf(ctx).CountTaskRuns(sessionID); cerr == nil && n <= 1 {
			previousSessionText = lr.previousSessionSummary(ctx, p, modelID, sessionID, dataDir)
		}
	}

	// thinkingRetries tracks consecutive retries when the model produces only
	// thinking content that hits the token limit. Retries never abort the task;
	// the thinking-loop detector (ThinkingLoopDetector) is the safety net against
	// infinite retry cycles.
	thinkingRetries := 0
	// truncatedRetries tracks automatic re-issues after a reply was cut mid-output
	// by the token budget (finish=length/max_tokens with partial output). Each
	// retry drops the truncated message and raises the output budget so the task
	// does not die half-finished. Bounded; after exhaustion the truncated reply is
	// kept and the UI shows the "reply truncated" banner with a manual continue.
	const maxTruncatedRetries = 2
	truncatedRetries := 0
	// badArgsRetries tracks transparent re-issues of the whole model call when
	// a tool call arrives with arguments that are not valid JSON (upstream
	// stream-assembly corruption). The corrupted response is dropped before
	// any tool runs and the request is re-issued through a fresh step so the
	// repair is invisible to the user. Bounded; after exhaustion the
	// executeTool entry guard rejects the bad call and reports it back to the
	// model as before. Declared at loop scope because the re-issue crosses
	// outer-loop steps (the in-step retry counters reset there).
	const maxBadArgsRetries = 2
	badArgsRetries := 0
	// windowFixRetries bounds automatic re-issues after a 400 "context length
	// exceeded" response: the learned real limit shrinks the context profile
	// and the request goes back through the outer loop so PlanContext compacts
	// before the next send.
	const maxWindowFixRetries = 2
	windowFixRetries := 0
	// maxOutputOverride raises max_completion_tokens above the reasoning-tier
	// budget for truncated-reply retries (0 = use the tier default). Capped at
	// MaxOutputTokensHigh — beyond that a re-issue is almost guaranteed to
	// truncate again, so the manual "continue" path takes over.
	maxOutputOverride := 0
	// 死循环检测：思考内容重复（每 1000 字检查一次）与工具重复调用。
	// 两者命中任一即中断任务，错误消息自带「重试」按钮。
	thinkingLoopDetector := NewThinkingLoopDetector()
	toolLoopDetector := NewToolLoopDetector()
	effectiveReasoningMode := reasoningMode
	initialViewportW, initialViewportH := viewportWidth, viewportHeight
	memoryTurnsSinceWrite := 0

	// P0: Track consecutive tool call rounds (steps where tools were executed).
	consecutiveToolCalls := 0
	// P1: Track the last tool call fingerprint (name+input) for duplicate detection.
	lastToolFingerprint := ""
	lastToolCallCount := 0
	// P2: Per-tool consecutive failure counters (tool name → count).
	toolConsecutiveFailures := make(map[string]int)
	compactionEpoch := 0
	lastStablePrefixHash := ""
	// summaryCooldownSteps defers tier-2 LLM summaries for a few model calls
	// after one ran (PlanContextParams.SummaryCooldown), so the threshold is
	// not summarized repeatedly in quick succession. Reset on every summary.
	const summaryCooldownStepsAfterSummary = 4
	summaryCooldownSteps := 0

	// MCP 不再注入工具 schema：只把「缓存的服务器清单 + instructions」写进系统
	// 提示词，真实工具列表由 mcp 网关工具在真正使用时连接获取（连接空闲 5 分钟
	// 自动断开，见 mcp.LazyProvider）。
	var cachedMCP []mcp.ServerInfo
	if activeMCP != nil && agent.AllowMCP {
		cachedMCP = activeMCP.Servers()
	}
	// Dynamic L0 content (MEMORY.md body + orientation block) is injected via
	// L1's per-turn memory block instead of the system prompt: it changes as
	// memory grows and indexes update, and keeping it out of BaseSystem keeps
	// the system-prefix KV cache valid across turns.
	var dynamicL0 strings.Builder
	if memoryMDContent != "" {
		dynamicL0.WriteString("## MEMORY.md（项目长期记忆）\n\n")
		dynamicL0.WriteString(truncateText(memoryMDContent, dynamicL0MaxChars))
	}
	if orientLite != "" {
		if dynamicL0.Len() > 0 {
			dynamicL0.WriteString("\n\n---\n\n")
		}
		dynamicL0.WriteString(orientLite)
	}
	dynamicText := strings.TrimSpace(dynamicL0.String())

	vpW, vpH := fixedSessionViewport(initialViewportW, initialViewportH, viewportWidth, viewportHeight)
	// Skills 列表每轮只扫描一次（安装/删除只发生在设置页），循环内保持
	// 稳定以维持 system 前缀的 KV cache。
	skillList, _ := skills.List()
	cachedBaseSystem := buildSystemPrompt(agent, workDir, dataDir, memoryEnabled, agentMDContent, memoryMDContent != "", cachedMCP, skillList, vpW, vpH)

	// Resolve tools once per loop for L0 schema + stable tools[] (KV cache).
	var toolsRegBoot *tool.Registry
	if toolsRegBoot = lr.toolsOf(ctx); toolsRegBoot == nil {
		toolsRegBoot = lr.Tools
	}
	agentToolsBoot := tool.ForAgentFromRegistries(agent.Tools, toolsRegBoot, lr.Tools)
	// callgraph 索引只在手动构建（UI 构建、callgraph 会话 sync_changed）后存在；
	// 未手动构建的项目不启用 callgraph 工具，避免模型对着空/缺索引反复落空后弃用。
	// callgraph 代理（图谱管理/构建入口）除外，它需要该工具来手动构建索引。
	if agent.ID != "callgraph" && !lr.callGraphIndexBuilt(ctx, dataDir) {
		agentToolsBoot = tool.ExcludeFromTools(agentToolsBoot, "callgraph")
		slog.Info("callgraph tool disabled: index not built", "dir", dataDir)
	}
	cachedProviderTools := make([]provider.ToolDefinition, 0, len(agentToolsBoot))
	for _, t := range agentToolsBoot {
		cachedProviderTools = append(cachedProviderTools, provider.ToolDefinition{
			Name:        t.ID(),
			Description: t.Description(),
			Parameters:  t.Parameters(),
		})
	}
	cachedProviderTools = sortProviderToolsByName(filterProviderTools(agent.ID, cachedProviderTools))
	if schema := formatToolSchemaForL0(cachedProviderTools); schema != "" {
		cachedBaseSystem += "\n\n" + schema
	}

	flushMemory := func(force bool) {
		if !memoryEnabled {
			return
		}
		if force || memoryTurnsSinceWrite >= MemoryWriteBatchSize {
			lr.writeMemory(ctx, sessionID, p, modelID)
			memoryTurnsSinceWrite = 0
		} else {
			memoryTurnsSinceWrite++
		}
	}

	// 代码分析/图谱索引不做任何自动同步（fsnotify watcher、周期 health check、
	// 工具内 sync 均已移除）；索引只在手动触发（callgraph 工具 sync 动作、
	// /callgraph/build）时更新。

	// 同一 turn 内图片只发一次：本 turn 已真实发送给模型的图片 hash（用户插入图
	// + read 工具图），后续 step 降级为描述/占位（见 image_once.go）。
	sentImages := newSentImageTracker()

	// P1：同 turn 冻结发送范围起点——turn 首 step 计算一次，后续 step 复用，
	// 避免 findTurnStartIndex 因消息尾部状态变化在 step 间漂移（前缀 KV cache
	// 必须字节稳定）。新 turn 或锚点失效（compaction 截断）才重新计算。
	turnFreeze := &turnStartFreeze{}
	// P1：每 step 发送载荷前缀 hash 链（debug 可观测同 turn 内前缀是否字节一致）。
	var prevSendHashes []string

outerLoop:
	for step := 1; step <= maxSteps; step++ {
		if step == maxSteps {
			slog.Warn("agent loop reached MaxSteps limit", "session", sessionID, "maxSteps", maxSteps)
		}
		slog.Debug("agent loop step", "session", sessionID, "step", step)

		// Keep the workspace handle alive against the idle reaper.
		if lr.RefreshWorkspace != nil {
			lr.RefreshWorkspace(workDir)
		}

		// Check for context cancellation at the start of each loop iteration
		if ctx.Err() != nil {
			slog.Debug("agent loop cancelled", "session", sessionID, "step", step)
			exitReason = "aborted"
			return ctx.Err()
		}

		// Load all messages for this session (retry on DB contention)
		var messages []*session.MessageWithParts
		for dbAttempt := 0; dbAttempt < 3; dbAttempt++ {
			messages, err = lr.storeOf(ctx).GetMessages(sessionID, "", 1000)
			if err == nil {
				break
			}
			slog.Warn("get messages failed, retrying", "session", sessionID, "attempt", dbAttempt+1, "err", err)
			if dbAttempt < 2 {
				time.Sleep(time.Duration(dbAttempt+1) * 500 * time.Millisecond)
			}
		}
		if err != nil {
			return fmt.Errorf("load messages: %w", err)
		}

		overrideTokens := 0
		if lr.GlobalDB != nil {
			if pref, ok, err := session.GetModelPreference(lr.GlobalDB, modelID); err == nil && ok {
				overrideTokens = pref.ContextWindowTokens
			}
		}
		if learned := LearnedContextLimits.Get(modelID); learned > 0 && (overrideTokens == 0 || learned < overrideTokens) {
			// A provider-reported hard limit (learned from a 400 overflow)
			// wins over a larger preference; a smaller user override stays.
			overrideTokens = learned
		}
		profile := ResolveContextProfileWithOverride(lr.Registry, modelID, p, overrideTokens)
		if id := lr.summarizerModelOverride(); id != "" {
			// User-chosen summarizer model (settings) beats the heuristic pick.
			profile.SummarizerModelID = id
		}

		// Check if we should continue: last assistant finished means done
		breakResult := shouldBreak(messages)
		// Truncated reply (finish=length/max_tokens with partial output): ending
		// the loop here kills the task half-finished with no error shown. Seal the
		// truncated reply and append a continuation prompt, then re-issue with a
		// larger output budget (max_completion_tokens doubles, capped at the global
		// maximum; the reasoning tier is untouched — downgrading it would only
		// shrink the room left for the actual reply). The partial reply is kept:
		// deleting it (the old behaviour) threw away content the user had already
		// seen and made the model rewrite it from scratch. Sealing + appending
		// happens in one transaction, so a failing retry can no longer destroy the
		// available answer. Bounded retries; on exhaustion the truncated reply is
		// kept and the UI shows its "continue" banner.
		if breakResult.truncated && truncatedRetries < maxTruncatedRetries {
			curMax := provider.ResolveMaxOutputTokens(effectiveReasoningMode)
			if maxOutputOverride > curMax {
				curMax = maxOutputOverride
			}
			if curMax < provider.MaxOutputTokensHigh {
				truncatedRetries++
				newMax := curMax * 2
				if newMax > provider.MaxOutputTokensHigh {
					newMax = provider.MaxOutputTokensHigh
				}
				maxOutputOverride = newMax

				truncatedMsg := messages[len(messages)-1]
				lr.appendTruncationContinuation(ctx, sessionID, truncatedMsg, agentName)
				backoff := thinkingRetryBackoff(truncatedRetries)
				slog.Warn("reply truncated at output token limit, re-issuing with larger budget",
					"session", sessionID, "finish", breakResult.finish, "attempt", truncatedRetries,
					"maxOutputTokens", newMax, "backoff", backoff)
				lr.Bus.Publish("loop.truncated-retry", map[string]any{
					"sessionId":      string(sessionID),
					"attempt":        truncatedRetries,
					"maxRetries":     maxTruncatedRetries,
					"maxTokens":      newMax,
					"backoffSeconds": int(backoff.Seconds()),
				})
				select {
				case <-ctx.Done():
					exitReason = "aborted"
					return ctx.Err()
				case <-time.After(backoff):
				}
				continue
			}
		}
		if breakResult.shouldBreak {
			last := messages[len(messages)-1]
			finish := "stop"
			if last.Info.Finish != nil {
				finish = *last.Info.Finish
			}
			// Turn-end: persist tool-result compression so next turn history is stable & smaller.
			// Only for completed turns — never rewrite mid-turn results.
			cfg := ToolCompressionConfigForProfile(profile)
			if memoryEnabled {
				cfg = applyToolCompressionEnv(ToolCompressionConfig{
					WriteToolCompress:          true,
					ReadKeepWindow:             profile.ToolReadKeepWindow + 3,
					MaxUncompressedReadBytes:   profile.ToolMaxUncompressedBytes,
					TotalToolResultTokenBudget: profile.ToolResultTokenBudget + profile.ToolResultTokenBudget/5,
					WriteToolSummaryMaxBytes:   200,
					ToolWindowKeep:             profile.ToolReadKeepWindow + 3,
				})
			}
			lr.persistToolResultCompression(ctx, sessionID, messages, cfg)
			// Summary checkpoints are created only by Tier 2/3/Force compaction,
			// not on every finished turn (KV-cache friendly).
			slog.Debug("agent loop breaking", "session", sessionID, "reason", "last assistant finished", "finish", finish, "totalMessages", len(messages))
			exitReason = finish
			flushMemory(true)
			return nil
		}
		if breakResult.retryNeeded {
			thinkingRetries++
			// 不再因重试次数耗尽而中断任务：重试持续进行（退避 +逐步关闭思考），
			// 无限重试风险由思考死循环检测（ThinkingLoopDetector）兜底——重复思考
			// 内容会被检测并中断。

			// Backoff before retrying (5s → 10s → 15s → … → 30s max)
			backoff := thinkingRetryBackoff(thinkingRetries)
			slog.Warn("retrying due to thinking overflow", "session", sessionID,
				"finish", breakResult.finish, "attempt", thinkingRetries,
				"backoff", backoff, "reasoningMode", effectiveReasoningMode)

			select {
			case <-ctx.Done():
				exitReason = "aborted"
				return ctx.Err()
			case <-time.After(backoff):
			}

			// Retry strategy: first 3 retries keep the same reasoning mode (just backoff),
			// then downgrade one step per retry until "none" is reached.
			if thinkingRetries > 3 {
				effectiveReasoningMode = downgradeReasoningMode(effectiveReasoningMode)
			}

			// Publish retry event so the frontend can show a hint.
			// maxRetries is 0 = unlimited (retries no longer abort the task;
			// the thinking-loop detector is the safety net).
			lr.Bus.Publish("loop.thinking-retry", map[string]any{
				"sessionId":      string(sessionID),
				"attempt":        thinkingRetries,
				"maxRetries":     0,
				"reasoningMode":  effectiveReasoningMode,
				"backoffSeconds": int(backoff.Seconds()),
			})

			// The loop will continue, which will create a new assistant message and retry
			// We need to remove the last assistant message (the one with only thinking)
			// so the loop can create a new one
			// Find the message before the last one to use as anchor
			var anchorID session.MessageID
			if len(messages) > 1 {
				anchorID = messages[len(messages)-2].Info.ID
			} else {
				// If there's only one message, we need to delete all messages
				// This shouldn't happen in normal flow, but handle it gracefully
				anchorID = ""
			}
			if anchorID != "" {
				if err := lr.storeOf(ctx).DeleteMessagesAfter(sessionID, anchorID); err != nil {
					slog.Error("failed to delete thinking-only message for retry", "err", err)
				}
			}
			// Continue to next iteration to retry
		}

		// Mid-run prompt injection ("send now" steering): materialize queued user
		// messages marked for immediate injection at this safe point — the previous
		// step's tools have finished and the next model call is about to start —
		// without aborting the current turn.
		if agentName == "build" {
			if injected := lr.injectQueuedPrompts(ctx, sessionID); len(injected) > 0 {
				messages = append(messages, injected...)
			}
		}

		// Create new assistant message
		assistantID := session.MessageID(id.NewMessageID())
		assistantMsg := &session.MessageInfo{
			ID:        assistantID,
			SessionID: sessionID,
			Role:      session.RoleAssistant,
			Agent:     agent.ID,
			Model:     modelID,
			ParentID:  lastUserMessageID(messages),
			CreatedAt: session.Now(),
		}
		if err := lr.storeOf(ctx).CreateMessage(assistantMsg); err != nil {
			return fmt.Errorf("create assistant message: %w", err)
		}

		// Reuse loop-cached tool list (stable order + L0 schema alignment).
		providerTools := cachedProviderTools
		var toolsReg *tool.Registry
		if toolsReg = lr.toolsOf(ctx); toolsReg == nil {
			toolsReg = lr.Tools
		}
		slog.Debug("resolved tools", "count", len(providerTools))

		system := cachedBaseSystem

		turnStartIdx := resolveTurnStart(messages, turnFreeze)
		var modelMessages []provider.ModelMessage
		// fallbackHistorySummary carries a hybrid on-the-fly summary of earlier
		// turns; empty when history is sent verbatim (or absent).
		var fallbackHistorySummary string
		if memoryEnabled {
			// Memory mode: current turn messages only; L1 appended as a trailing user message.
			memOpts := convertOptsForMemoryTurn(messages, turnStartIdx)
			modelMessages = toProviderMessages(messages, true, messages, turnStartIdx, memOpts)
		} else {
			// Current user turn messages; earlier turns live in L1 (appended as a trailing user message, not system).
			// When L1 is empty (no compaction summary and no memory), fall back to including
			// a few previous user turns so the model retains conversation context —
			// summarized into L1 first when they are too large to send verbatim.
			if turnStartIdx >= 0 && turnStartIdx < len(messages) {
				opts := convertOptsForTurn(messages, turnStartIdx)
				currentTurn := messages[turnStartIdx:]
				if historyCfg.CarryHistory && compactionSummary == "" && recentTaskSummariesText == "" {
					if sum, ok := lr.summarizeFallbackHistory(ctx, p, modelID, profile, system, providerTools, messages, turnStartIdx, summaryItemRef{SessionID: sessionID, WorkDir: dataDir}); ok {
						fallbackHistorySummary = sum
					} else {
						currentTurn = prependFallbackHistory(messages, turnStartIdx, "")
					}
				}
				modelMessages = toProviderMessages(currentTurn, false, messages, turnStartIdx, opts)
			} else {
				// Turn start unknown — never send the full history: long sessions
				// would blow past the context window and bypass every truncation
				// design. Degrade to the most recent turns instead.
				// 降级起点同样按 ID 冻结（fallbackTailTurns 依赖消息尾部，未冻结
				// 会与 findTurnStartIndex 一样在 step 间漂移）。
				degradedStart := turnFreeze.degraded
				if degradedStart < 0 || degradedStart >= len(messages) {
					degradedStart = fallbackTailTurns(messages, fallbackHistoryTurns)
				}
				opts := convertOptsForTurn(messages, degradedStart)
				modelMessages = toProviderMessages(messages[degradedStart:], false, messages, degradedStart, opts)
			}
		}

		// 图片只发一次：历史图片只在所属 user turn 内带给模型，跨 turn 立即
		// 降级为文字描述（描述异步生成、按图 hash 缓存定稿），后续轮次不再
		// 全量重发图片（无状态 API 每轮按视觉 token 计费）。仅发送侧内存降级，
		// DB 保留原图——前端聊天记录里的图片照常展示。须在压缩规划前应用，
		// 让 token 估算与 tier 判定基于实际发送的降级消息。
		modelMessages = dropStaleImages(modelMessages, imageProtectRecentUserTurns, lr.imageDescriberFor(p, modelID))
		// 发送前统一压缩所有图片（兜底：旧库原图、遗漏入口），保证每次发送
		// 给模型的图片都是压缩过的。
		modelMessages = compressMessageImages(modelMessages)
		// 同一 turn 内图片只发一次：本 turn 前序 step 已发送过的图片（以及本次
		// 请求内重复出现的同一张）降级为描述/占位，不再重复计视觉 token。
		// sentThisStep 是本次请求实际附带的图片，在响应被采纳后才 mark（见下），
		// 避免重试/失败先把图丢掉。
		var sentThisStep []string
		modelMessages, sentThisStep = dropSentImages(modelMessages, sentImages, lr.imageDescriberFor(p, modelID))

		// Refresh the agent's own checklist every step: task_summary(record/done)
		// and task_summary(progress) write to the DB, and a long turn runs many
		// steps — without re-reading them the model would lose sight of its TODO
		// list right after writing it, which is the main reason multi-step work
		// stalls half-way. A failed read keeps the previous rendering; the text
		// only changes when the model actually changed something, so the cached
		// prefix stays stable.
		if historyCfg.CarryHistory {
			if st := lr.storeOf(ctx); st != nil {
				if items, ierr := st.ListOpenItemsFor(dataDir, sessionID, openItemsLimit); ierr == nil {
					openItems = items
				}
				if s, serr := st.Get(sessionID); serr == nil && s != nil {
					if progress, ok := session.ProgressSummaryText(s.TaskSummary); ok {
						currentProgressText = progress
					} else {
						currentProgressText = ""
					}
				}
			}
		}

		l1Summary := compactionSummary
		if memoryEnabled {
			memBlock := strings.TrimSpace(dynamicText + "\n\n" + memoryText)
			l1Summary = composeL1Summary(memBlock, compactionSummary)
		} else if dynamicText != "" {
			l1Summary = composeL1Summary(dynamicText, compactionSummary)
		}
		// Prepend recent task summaries to L1 so the model knows what was done before.
		if recentTaskSummariesText != "" {
			recentBlock := "## 历史任务摘要\n\n" + flattenL1Section(recentTaskSummariesText)
			if l1Summary == "" {
				l1Summary = recentBlock
			} else {
				l1Summary = recentBlock + "\n\n---\n\n" + l1Summary
			}
		}
		// Previous-session digest goes first — the carry-over a new
		// conversation needs to pick up where the last one left off.
		if previousSessionText != "" {
			prevBlock := previousSessionBlockTitle + "\n\n" + flattenL1Section(previousSessionText)
			if l1Summary == "" {
				l1Summary = prevBlock
			} else {
				l1Summary = prevBlock + "\n\n---\n\n" + l1Summary
			}
		}
		// Progress and open items head L1 as ONE block — the most actionable
		// carry-over context (where the work stands, what is still unfinished).
		// They are merged because models restated their progress as a recorded
		// todo, which used to be injected twice with two separate char budgets.
		taskBlockText := flattenL1Section(taskBlocks(currentProgressText, openItems))
		if taskBlockText != "" {
			if l1Summary == "" {
				l1Summary = taskBlockText
			} else {
				l1Summary = taskBlockText + "\n\n---\n\n" + l1Summary
			}
		}
		// Hybrid fallback: summarized earlier turns ride in L1 instead of the
		// message stream when they were too large to send verbatim.
		if fallbackHistorySummary != "" {
			fbBlock := "## 历史对话摘要\n\n" + flattenL1Section(fallbackHistorySummary)
			if l1Summary == "" {
				l1Summary = fbBlock
			} else {
				l1Summary = fbBlock + "\n\n---\n\n" + l1Summary
			}
		}

		planResult := lr.PlanContext(PlanContextParams{
			Ctx:             ctx,
			Provider:        p,
			ChatModelID:     modelID,
			Profile:         profile,
			BaseSystem:      system,
			SessionSummary:  l1Summary,
			Messages:        modelMessages,
			Tools:           providerTools,
			SummaryCooldown: summaryCooldownSteps > 0,
			TokenScale:      GlobalTokenCalibrator.Scale(modelID),
			SessionID:       sessionID,
			WorkDir:         dataDir,
		})
		if planResult.DidCompact && planResult.CacheReset {
			summaryCooldownSteps = summaryCooldownStepsAfterSummary
		} else if summaryCooldownSteps > 0 {
			summaryCooldownSteps--
		}
		if planResult.DidCompact {
			// Only the compaction checkpoint is persisted: memory, task todos,
			// task summaries and other per-step blocks are rebuilt every step
			// and would duplicate/accumulate in the session row otherwise.
			persistSummary := stripEphemeralL1Blocks(planResult.SessionSummary)
			if persistSummary != compactionSummary {
				compactionSummary = persistSummary
				if err := lr.storeOf(ctx).UpdateCompactionSummary(sessionID, compactionSummary); err != nil {
					slog.Error("persist compaction summary", "err", err)
				}
			}
			// Persist tool compression alongside compaction so DB history matches what we send.
			// Only for small compaction (structure-preserving); summary already dropped history.
			cfg := ToolCompressionConfigForProfile(profile)
			if memoryEnabled {
				cfg = ToolCompressionConfigForProfile(profile)
				cfg.ReadKeepWindow += 3
				cfg.ToolWindowKeep += 3
			}
			if !planResult.CacheReset {
				lr.persistToolResultCompression(ctx, sessionID, messages, cfg)
			}
			if planResult.CacheReset {
				compactionEpoch++
			}
			prefixSnap := ComputeStablePrefixSnapshot(
				system, planResult.SessionSummary, providerTools, compactionEpoch, lastStablePrefixHash,
			)
			lastStablePrefixHash = prefixSnap.Hash
			lr.recordCompactionEvent(ctx, sessionID, planResult.Reason,
				planResult.TokensBefore, planResult.TokensAfter,
				len(modelMessages), len(planResult.Messages),
				planResult.Tier, profile.ContextWindowTokens, profile.ContextWindowSource, planResult.CacheReset,
				prefixSnap.StablePrefixTokens, prefixSnap.Hash, compactionEpoch)
			cacheable := EstimateCacheablePrefixTokens(system)
			msgReduction := 0.0
			if len(modelMessages) > 0 && len(planResult.Messages) < len(modelMessages) {
				msgReduction = float64(len(modelMessages)-len(planResult.Messages)) / float64(len(modelMessages)) * 100
			}
			slog.Info("压缩后 KV cache 可复用估算",
				"session", sessionID,
				"tier", planResult.Tier,
				"cache_reset", planResult.CacheReset,
				"window", profile.ContextWindowTokens,
				"window_source", profile.ContextWindowSource,
				"cacheable_l0_tokens", cacheable,
				"stable_prefix_tokens", prefixSnap.StablePrefixTokens,
				"prefix_hash", prefixSnap.Hash,
				"prefix_hash_changed", prefixSnap.PrefixHashChanged,
				"compaction_epoch", compactionEpoch,
				"l1_tokens", estimateTextTokens(planResult.SessionSummary),
				"msg_tokens", planResult.TokensAfter-cacheable-estimateTextTokens(planResult.SessionSummary)-estimateToolTokens(providerTools),
				"msg_reduction", fmt.Sprintf("%.1f%%", msgReduction),
				"token_reduction", fmt.Sprintf("%.1f%%", EstimateCompactionRatio(planResult.TokensBefore, planResult.TokensAfter)*100),
			)
			lr.Bus.Publish("loop.compacted", map[string]any{
				"sessionId":      string(sessionID),
				"reason":         planResult.Reason,
				"tier":           planResult.Tier,
				"tokensBefore":   planResult.TokensBefore,
				"tokensAfter":    planResult.TokensAfter,
				"messagesBefore": len(modelMessages),
				"messagesAfter":  len(planResult.Messages),
				"cacheReset":     planResult.CacheReset,
				"window":         profile.ContextWindowTokens,
			})
		}

		// L1 is split by change frequency: the stable blocks (memory,
		// compaction checkpoint, historical summaries) ride inside the first
		// user message so they stay within the provider prefix cache, while
		// the volatile task/todo block goes into a dedicated trailing user
		// message that the cache breakpoint skips. Sending the whole 7-9K L1
		// as the tail (previous behavior) re-processed it every step and
		// capped the hit rate at 1 - tail/input (observed 79-82%).
		stableCtx, volatileCtx := splitSessionContextByVolatility(planResult.SessionSummary)
		streamMessages, stableInjected := injectStableSessionContextIntoFirstUser(planResult.Messages, stableCtx)
		if !stableInjected && stableCtx != "" {
			// No first user message to anchor to — fold stable into the tail
			// so the context is never dropped.
			if volatileCtx == "" {
				volatileCtx = stableCtx
			} else {
				volatileCtx = stableCtx + "\n\n---\n\n" + volatileCtx
			}
		}
		streamMessages, hasTrailingContext := injectSessionContextAsTrailing(streamMessages, volatileCtx)
		// P1：每 step 记录发送载荷前缀 hash（debug 级）。同 turn 内多 step 的
		// 公共前缀必须字节一致；「同位置 hash 不同」= 前缀中途被改写，打 warning
		// 定位翻转点（压缩 step 改写属预期，跳过告警）。
		if slog.Default().Enabled(ctx, slog.LevelDebug) {
			curSendHashes := hashSendPayloadPrefix(system, streamMessages)
			if len(prevSendHashes) > 0 && !planResult.DidCompact {
				common := commonPrefixLen(curSendHashes, prevSendHashes)
				if common > 0 && common < len(curSendHashes) && common < len(prevSendHashes) {
					slog.Warn("send payload prefix rewritten mid-turn",
						"session", sessionID, "step", step,
						"common_prefix", common,
						"prev_len", len(prevSendHashes), "cur_len", len(curSendHashes))
				}
			}
			tail := curSendHashes
			if len(tail) > 3 {
				tail = tail[len(tail)-3:]
			}
			slog.Debug("send payload prefix hash", "session", sessionID, "step", step,
				"system", curSendHashes[0], "msg_count", len(curSendHashes)-1, "tail", tail)
			prevSendHashes = curSendHashes
		}
		if !planResult.DidCompact || !planResult.CacheReset {
			// This hash exists only to feed the slog.Debug below (and seed
			// lastStablePrefixHash for it) — skip the sha256 over the full
			// system+summary+tools payload on every step when debug logging
			// is disabled, since nothing else reads the result.
			if slog.Default().Enabled(ctx, slog.LevelDebug) {
				prefixSnap := ComputeStablePrefixSnapshot(
					system, planResult.SessionSummary, providerTools, compactionEpoch, lastStablePrefixHash,
				)
				if lastStablePrefixHash == "" {
					lastStablePrefixHash = prefixSnap.Hash
				} else if prefixSnap.PrefixHashChanged && !planResult.CacheReset {
					slog.Debug("stable prefix hash changed without summary cache reset",
						"session", sessionID,
						"prev", lastStablePrefixHash,
						"next", prefixSnap.Hash,
						"epoch", compactionEpoch,
					)
					lastStablePrefixHash = prefixSnap.Hash
				}
			}
		}

		// Publish the per-block context composition so the UI can show what
		// the latest request carried (disclosure panel). Estimates only.
		{
			msgTokens := 0
			for _, m := range streamMessages {
				msgTokens += estimateMessageTokens(m)
			}
			blocks := []ContextBlock{
				{Name: "L0（system+工具 schema）", Tokens: EstimateCacheablePrefixTokens(system) + estimateToolTokens(providerTools)},
				{Name: "任务与待办", Tokens: estimateTextTokens(taskBlockText)},
				{Name: "历史任务摘要", Tokens: estimateTextTokens(recentTaskSummariesText)},
				{Name: "MEMORY.md/定向块", Tokens: estimateTextTokens(dynamicText)},
				{Name: "Agentic Memory", Tokens: estimateTextTokens(memoryText)},
				{Name: "压缩摘要", Tokens: estimateTextTokens(compactionSummary)},
				{Name: "当前轮消息", Tokens: msgTokens},
			}
			total := 0
			for _, b := range blocks {
				total += b.Tokens
			}
			lr.recordComposition(ContextComposition{
				SessionID: string(sessionID),
				Window:    profile.ContextWindowTokens,
				Total:     total,
				Blocks:    blocks,
				At:        session.Now(),
			})
		}

		maxOutputTokens := provider.ResolveMaxOutputTokens(effectiveReasoningMode)
		if maxOutputOverride > maxOutputTokens {
			maxOutputTokens = maxOutputOverride
		}
		streamReq := provider.StreamRequest{
			Model:          modelID,
			BaseSystem:     system,
			SessionSummary: "", // intentionally empty — L1 is appended as a trailing user message
			Messages:       streamMessages,
			Tools:          providerTools,
			Abort:          ctx,
			SessionID:      string(sessionID),
			CacheControl: &provider.CacheControl{
				Enabled:            true,
				BreakpointMessages: true,
				// The trailing Session Context message changes almost every step;
				// keep the message breakpoint on the last stable message so the
				// history prefix stays cacheable.
				BreakpointSkipLast: hasTrailingContext,
			},
			ReasoningMode: effectiveReasoningMode,
			MaxTokens:     maxOutputTokens,
			RequestParams: lr.modelRequestParams(modelID),
		}

		// Estimated input size of the request actually sent — compared with
		// the provider's usage.prompt_tokens to calibrate the estimator.
		estimatedInputTokens := estimateRequestTokens(streamReq)

		if planResult.DidCompact {
			slog.Info("✅ 上下文压缩已执行",
				"session", sessionID,
				"reason", planResult.Reason,
				"tier", planResult.Tier,
				"cache_reset", planResult.CacheReset,
				"messages_before", len(modelMessages),
				"messages_after", len(planResult.Messages),
				"tokens_before", planResult.TokensBefore,
				"tokens_after", planResult.TokensAfter,
				"reduction", fmt.Sprintf("%.1f%%", float64(planResult.TokensBefore-planResult.TokensAfter)/float64(planResult.TokensBefore)*100),
			)
		} else {
			slog.Debug("❌ 未执行上下文压缩",
				"session", sessionID,
				"tokens", planResult.TokensBefore,
				"softLimit", profile.SoftLimitTokens,
				"hardLimit", profile.HardLimitTokens,
			)
		}

		slog.Debug("calling LLM", "session", sessionID, "step", step, "model", modelID,
			"messages", len(streamReq.Messages), "tokensEst", planResult.TokensAfter,
			"contextWindow", profile.ContextWindowTokens, "softLimit", profile.SoftLimitTokens)

		// Debug logger: log LLM request
		var dbgReqID int
		if dl != nil && dl.Enabled() {
			dbgReqID = dl.LLMRequest(step, modelID, len(streamReq.Messages), len(providerTools))
			dl.LLMRequestDetail(dbgReqID, streamReq)
		}

		// 🔍 调试: 输出实际发送的消息详情
		if planResult.DidCompact {
			slog.Info("📤 即将发送压缩后的请求",
				"session", sessionID,
				"actual_messages_count", len(streamReq.Messages),
				"session_summary_len", len(streamReq.SessionSummary),
				"base_system_len", len(streamReq.BaseSystem),
			)
		}

		// midStreamRetries bounds re-issued streams after a transient mid-stream error.
		// It is declared before the label so it accumulates across goto backjumps.
		midStreamRetries := 0
		// zeroContentRetries bounds re-issued streams when the provider reports a
		// terminal finish (e.g. stop) but sent no text/reasoning/tool calls at all.
		// Also declared before the label so the counter survives goto backjumps.
		zeroContentRetries := 0
		// turnRetryBudget bounds the TOTAL stream re-issues for one model response
		// (mid-stream transient + zero-content combined). Without it, a broken
		// gateway that alternates between cutting the stream and returning empty
		// completions could burn up to midStream+zeroContent retries back-to-back
		// before either counter notices — each retry costing a full model call.
		turnRetryBudget := 0
		const maxTurnRetryBudget = 4
	streamRetry:
		var streamCh <-chan provider.StreamEvent
		var streamErr error
		const maxRetries = 10
		const maxMidStreamRetries = 3
		llmStartTime := time.Now()
		for attempt := 1; attempt <= maxRetries; attempt++ {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			streamCh, streamErr = p.StreamChat(ctx, streamReq)
			if streamErr == nil {
				break
			}
			slog.Debug("stream chat attempt failed, will retry",
				"session", sessionID, "attempt", attempt, "max_retries", maxRetries,
				"err", streamErr, "provider", p.ID())
			if attempt < maxRetries && isTransientError(streamErr) {
				// Exponential backoff 5s → … → 30s (capped at 30s).
				backoff := loopRetryBackoff(attempt)
				select {
				case <-ctx.Done():
					exitReason = "aborted"
					return ctx.Err()
				case <-time.After(backoff):
				}
				continue
			}
			// Non-transient or exhausted retries — 记录完整错误上下文
			errStr := streamErr.Error()
			assistantMsg.Error = &errStr
			finish := "error"
			assistantMsg.Finish = &finish
			lr.storeOf(ctx).UpdateMessage(assistantMsg)
			lr.Bus.Publish("message.updated", assistantMsg)
			// 重试全部耗尽或遇到不可重试错误，打印一次 Error 级别日志
			slog.Error("stream chat failed",
				"session", sessionID,
				"attempts", attempt,
				"max_retries", maxRetries,
				"err", streamErr,
				"provider", p.ID(),
			)
			// Debug logger: log stream error
			if dl != nil && dl.Enabled() {
				dl.LLMError(dbgReqID, streamErr, time.Since(llmStartTime))
			}
			return fmt.Errorf("stream chat: %w", streamErr)
		}
		// Guard: loop exhausted all attempts via continue without returning (edge case)
		if streamErr != nil {
			errStr := streamErr.Error()
			assistantMsg.Error = &errStr
			finish := "error"
			assistantMsg.Finish = &finish
			lr.storeOf(ctx).UpdateMessage(assistantMsg)
			lr.Bus.Publish("message.updated", assistantMsg)
			slog.Error("stream chat exhausted all retries",
				"session", sessionID,
				"max_retries", maxRetries,
				"last_err", streamErr,
				"provider", p.ID(),
			)
			return fmt.Errorf("stream chat: %w", streamErr)
		}

		// Process stream events
		var currentText strings.Builder
		var currentReasoning strings.Builder
		var pendingToolCalls []pendingToolCall
		// P3: per-response tool call admission control (fresh for each model response).
		toolCallGate := newToolCallAdmission(MaxToolCallsPerResponse)
		var finishReason string
		var streamUsage *provider.TokenUsage
		var streamResponseEvents []provider.StreamEvent
		// 流诊断：记录流开始时间与各事件计数，流结束时写入消息 Metadata，
		// 事后排查「无回复/断流」无需抓包。
		streamStartTime := time.Now()
		var streamErrCount int

		// Streaming text part: created on first delta and flushed to DB periodically
		// so the UI shows live output instead of waiting for the full response.
		var streamTextPart *session.Part
		var lastTextFlush time.Time
		const textFlushInterval = 300 * time.Millisecond

		// Streaming reasoning part: same pattern — accumulate deltas into one part
		// instead of creating a new Part per thinking chunk.
		var streamReasoningPart *session.Part
		var lastReasoningFlush time.Time
		const reasoningFlushInterval = 1 * time.Second

		flushReasoningPart := func(final bool) {
			if currentReasoning.Len() == 0 || streamReasoningPart == nil {
				return
			}
			if !final && time.Since(lastReasoningFlush) < reasoningFlushInterval {
				return
			}
			text := currentReasoning.String()
			// Truncate extremely long reasoning to avoid flooding DB and UI
			const maxReasoningLen = 50_000
			if len(text) > maxReasoningLen {
				text = text[:maxReasoningLen] + "\n... (truncated)"
			}
			reasonData, _ := json.Marshal(session.ReasoningPartData{Text: text})
			streamReasoningPart.Data = reasonData
			streamReasoningPart.UpdatedAt = session.Now()
			lr.storeOf(ctx).UpdatePart(streamReasoningPart)
			lastReasoningFlush = time.Now()
			lr.Bus.Publish("message.part.updated", map[string]string{
				"messageId": string(assistantID),
				"sessionId": string(sessionID),
				"partId":    string(streamReasoningPart.ID),
			})
		}

		flushTextPart := func(final bool) {
			if currentText.Len() == 0 || streamTextPart == nil {
				return
			}
			if !final && time.Since(lastTextFlush) < textFlushInterval {
				return
			}
			textData, _ := json.Marshal(session.TextPartData{Text: currentText.String()})
			streamTextPart.Data = textData
			streamTextPart.UpdatedAt = session.Now()
			lr.storeOf(ctx).UpdatePart(streamTextPart)
			lastTextFlush = time.Now()
			lr.Bus.Publish("message.part.updated", map[string]string{
				"messageId": string(assistantID),
				"sessionId": string(sessionID),
				"partId":    string(streamTextPart.ID),
			})
		}

		// Streaming tool-input preview: the tool part is created from the first
		// arguments fragment, so without periodic flushes the UI would show an
		// empty input ("{}") for the whole pending/running phase. Flush the
		// accumulated (possibly truncated-repaired) input into the part on a
		// throttle, and once more at call end so long scripts are visible while
		// they are still being streamed.
		var lastToolInputFlush = make(map[string]time.Time)
		const toolInputFlushInterval = 300 * time.Millisecond
		flushToolInputPreview := func(tc pendingToolCall, final bool) {
			if tc.PartID == "" {
				return
			}
			now := time.Now()
			if !final {
				if last, ok := lastToolInputFlush[tc.CallID]; ok && now.Sub(last) < toolInputFlushInterval {
					return
				}
			}
			lastToolInputFlush[tc.CallID] = now
			part, err := lr.storeOf(ctx).GetPart(tc.PartID)
			if err != nil || part == nil {
				return
			}
			var toolData session.ToolPartData
			if err := json.Unmarshal(part.Data, &toolData); err != nil {
				toolData = session.ToolPartData{}
			}
			// Never touch finalized states: the executor owns completed/error.
			if toolData.State.Status != session.ToolPending && toolData.State.Status != session.ToolRunning {
				return
			}
			input := previewToolInput(tc.Input)
			if final {
				input = safeToolInput(tc.Input)
			}
			toolData.Tool = tc.Name
			toolData.CallID = tc.CallID
			toolData.State.Input = input
			updated, err := json.Marshal(toolData)
			if err != nil || len(updated) == 0 {
				return
			}
			part.Data = updated
			part.UpdatedAt = session.Now()
			lr.storeOf(ctx).UpdatePart(part)
			lr.Bus.Publish("message.part.updated", session.PartUpdatedEvent{
				MessageID: string(assistantID),
				SessionID: string(sessionID),
				PartID:    string(part.ID),
				FullPart:  part,
			})
		}

		for evt := range streamCh {
			if dl != nil && dl.Enabled() {
				streamResponseEvents = append(streamResponseEvents, evt)
				dl.LLMResponseDetail(dbgReqID, evt)
			}
			// Check for context cancellation while processing stream events
			if ctx.Err() != nil {
				slog.Debug("agent loop cancelled during stream processing", "session", sessionID)
				flushTextPart(true)
				flushReasoningPart(true)
				// Mark the assistant message as aborted
				abortedReason := "aborted"
				assistantMsg.Finish = &abortedReason
				lr.storeOf(ctx).UpdateMessage(assistantMsg)
				lr.Bus.Publish("message.updated", assistantMsg)
				exitReason = "aborted"
				return ctx.Err()
			}

			switch evt.Type {
			case provider.EventTextDelta:
				currentText.WriteString(evt.Text)
				if streamTextPart == nil {
					// Create the part in DB on first delta so the client can see text arriving
					textData, _ := json.Marshal(session.TextPartData{Text: currentText.String()})
					newTextPart := &session.Part{
						ID:        session.PartID(id.NewPartID()),
						MessageID: assistantID,
						SessionID: sessionID,
						Type:      session.PartText,
						Data:      textData,
						CreatedAt: session.Now(),
						UpdatedAt: session.Now(),
					}
					if err := lr.storeOf(ctx).CreatePart(newTextPart); err != nil {
						slog.Error("create streaming text part", "err", err)
					} else {
						streamTextPart = newTextPart
						lastTextFlush = time.Now()
						lr.Bus.Publish("message.part.updated", map[string]string{
							"messageId": string(assistantID),
							"sessionId": string(sessionID),
							"partId":    string(newTextPart.ID),
						})
					}
				} else {
					flushTextPart(false)
				}

			case provider.EventUsage:
				if evt.Usage != nil {
					u := *evt.Usage
					streamUsage = &u
					GlobalTokenCalibrator.Observe(modelID, estimatedInputTokens, u.InputTokens)
				}

			case provider.EventToolCallStart:
				callID := strings.TrimSpace(evt.ToolCallID)
				if callID == "" {
					// Some OpenAI-compatible providers omit tool_call id on the first chunk.
					callID = "call_" + string(id.NewPartID())
				}
				startName := tool.CanonicalName(evt.ToolName)
				// 入口防御：空名 tool call 直接丢弃。名字为空的调用既无法解析到
				// 工具（executeTool 必然 unknown tool），又会在 tool-result 配对中
				// 留下空名 part；它来自上游把文本（如思考里的字面工具标签）误解析
				// 成凭空调用、或流尾强制 flush 名字未到达的 pending 调用。
				// 丢弃后模型本轮拿不到结果，会自行发起正常调用。
				if startName == "" {
					slog.Warn("dropping tool call with empty name",
						"session", sessionID, "callId", callID, "inputLen", len(evt.ToolInput))
					lr.Bus.Publish("loop.tool-guard", map[string]any{
						"sessionId": string(sessionID),
						"guard":     "empty_tool_name",
						"callId":    callID,
						"reason":    "tool call 无工具名（疑似上游误解析），已丢弃",
					})
					break
				}
				// P3: per-response admission control — drop only once the
				// per-response flood cap is exceeded, at receive time, before
				// any part is created or executed. Dropped calls are absent
				// from pendingToolCalls, so they never enter the next
				// request's tool_calls and cannot cause a tool_call/tool_result
				// mismatch. Content-based duplicate detection is NOT done here
				// (see toolCallAdmission doc comment) — it happens later (P1)
				// once arguments have fully streamed in.
				if ok, reason := toolCallGate.allow(); !ok {
					slog.Warn("P3: dropping tool call from single response",
						"session", sessionID, "tool", startName, "callId", callID, "reason", reason)
					lr.Bus.Publish("loop.tool-guard", map[string]any{
						"sessionId": string(sessionID),
						"guard":     "P3_response_flood",
						"tool":      startName,
						"callId":    callID,
						"reason":    reason,
					})
					break
				}
				tc := pendingToolCall{
					CallID: callID,
					Name:   tool.CanonicalName(evt.ToolName),
					Input:  evt.ToolInput,
				}
				pendingToolCalls = append(pendingToolCalls, tc)

				// Create tool part
				toolInput := previewToolInput(evt.ToolInput)
				toolData, err := json.Marshal(session.ToolPartData{
					Tool:   tc.Name,
					CallID: callID,
					State: session.ToolState{
						Status: session.ToolPending,
						Input:  toolInput,
					},
				})
				if err != nil || len(toolData) == 0 {
					// Never persist a nil/empty part.Data: the follow-up
					// unmarshal would yield a zero ToolPartData and wipe
					// Tool/CallID on the next update.
					slog.Error("marshal tool part data, using fallback", "err", err, "tool", tc.Name, "callId", callID)
					toolData = []byte(`{"tool":` + strconv.Quote(tc.Name) + `,"callId":` + strconv.Quote(callID) +
						`,"state":{"status":"pending","input":{}}}`)
				}
				toolPart := &session.Part{
					ID:        session.PartID(id.NewPartID()),
					MessageID: assistantID,
					SessionID: sessionID,
					Type:      session.PartTool,
					Data:      toolData,
					CreatedAt: session.Now(),
					UpdatedAt: session.Now(),
				}
				if err := lr.storeOf(ctx).CreatePart(toolPart); err != nil {
					slog.Error("create tool part", "err", err)
				}
				tc.PartID = toolPart.ID
				pendingToolCalls[len(pendingToolCalls)-1] = tc

				lr.Bus.Publish("message.part.updated", session.PartUpdatedEvent{
					MessageID: string(assistantID),
					SessionID: string(sessionID),
					PartID:    string(toolPart.ID),
					FullPart:  toolPart,
				})

			case provider.EventToolCallDelta:
				// Accumulate tool input deltas
				for i := range pendingToolCalls {
					if pendingToolCalls[i].CallID == evt.ToolCallID {
						pendingToolCalls[i].Input = append(pendingToolCalls[i].Input, evt.ToolInput...)
						flushToolInputPreview(pendingToolCalls[i], false)
						break
					}
				}

			case provider.EventToolCallEnd:
				// Finalize tool input
				for i := range pendingToolCalls {
					if pendingToolCalls[i].CallID == evt.ToolCallID {
						pendingToolCalls[i].Ready = true
						flushToolInputPreview(pendingToolCalls[i], true)
						break
					}
				}

			case provider.EventReasoning:
				currentReasoning.WriteString(evt.Text)
				// 思考死循环检测：每累积 1000 字检查一次重复，命中即中断任务
				// （错误消息自带「重试」按钮），替代旧的按长度/次数中断。
				if looping, reason := thinkingLoopDetector.Add(evt.Text); looping {
					slog.Warn("thinking dead loop detected, interrupting task",
						"session", sessionID, "reason", reason)
					flushTextPart(true)
					flushReasoningPart(true)
					loopErr := fmt.Sprintf("检测到思考死循环（%s），已中断任务。", reason)
					assistantMsg.Error = &loopErr
					loopFinish := "error"
					assistantMsg.Finish = &loopFinish
					if err := lr.storeOf(ctx).UpdateMessage(assistantMsg); err != nil {
						slog.Error("update message for thinking loop interrupt", "err", err)
					}
					lr.Bus.Publish("message.updated", assistantMsg)
					// 排空剩余流事件，避免 provider goroutine 写满 channel 后阻塞泄漏。
					go func() {
						for range streamCh {
						}
					}()
					exitReason = "thinking-loop"
					return nil
				}
				if streamReasoningPart == nil {
					text := currentReasoning.String()
					const maxReasoningLen = 50_000
					if len(text) > maxReasoningLen {
						text = text[:maxReasoningLen] + "\n... (truncated)"
					}
					reasonData, _ := json.Marshal(session.ReasoningPartData{Text: text})
					newReasoningPart := &session.Part{
						ID:        session.PartID(id.NewPartID()),
						MessageID: assistantID,
						SessionID: sessionID,
						Type:      session.PartReasoning,
						Data:      reasonData,
						CreatedAt: session.Now(),
						UpdatedAt: session.Now(),
					}
					if err := lr.storeOf(ctx).CreatePart(newReasoningPart); err != nil {
						slog.Error("create streaming reasoning part", "err", err)
					} else {
						streamReasoningPart = newReasoningPart
						lastReasoningFlush = time.Now()
						lr.Bus.Publish("message.part.updated", map[string]string{
							"messageId": string(assistantID),
							"sessionId": string(sessionID),
							"partId":    string(newReasoningPart.ID),
						})
					}
				} else {
					flushReasoningPart(false)
				}

			case provider.EventFinish:
				if evt.FinishReason != nil {
					finishReason = *evt.FinishReason
				}

			case provider.EventError:
				streamErrCount++
				errStr := evt.Error
				// A transient transport-level stream error (e.g. HTTP/2 INTERNAL_ERROR from the
				// provider) that occurs before ANY content was committed is safe to retry: no
				// text/reasoning/tool part reached the DB or UI, so re-streaming produces no dupes.
				if midStreamRetries < maxMidStreamRetries &&
					turnRetryBudget < maxTurnRetryBudget &&
					isTransientError(fmt.Errorf("%s", errStr)) &&
					streamTextPart == nil && streamReasoningPart == nil && len(pendingToolCalls) == 0 {
					midStreamRetries++
					turnRetryBudget++
					backoff := loopRetryBackoff(midStreamRetries)
					slog.Warn("mid-stream transient error, restarting stream",
						"session", sessionID, "provider", p.ID(), "model", modelID,
						"attempt", midStreamRetries, "max", maxMidStreamRetries,
						"backoff", backoff.String(), "err", errStr,
					)
					select {
					case <-ctx.Done():
						exitReason = "aborted"
						return ctx.Err()
					case <-time.After(backoff):
					}
					goto streamRetry
				}
				// Context-window overflow: the request does not fit the model.
				// Learn the real limit when the provider states one, shrink the
				// profile and re-issue through the outer loop so the next
				// PlanContext compacts before sending. Only safe when nothing
				// has streamed yet — same admission rule as the transient path.
				if windowFixRetries < maxWindowFixRetries &&
					streamTextPart == nil && streamReasoningPart == nil && len(pendingToolCalls) == 0 {
					if limit, ok := MatchContextLengthError(errStr); ok {
						windowFixRetries++
						if limit > 0 {
							LearnedContextLimits.Observe(modelID, limit)
						} else {
							LearnedContextLimits.Observe(modelID, int(float64(profile.ContextWindowTokens)*0.8))
						}
						slog.Warn("context window overflow, shrinking and re-issuing",
							"session", sessionID, "provider", p.ID(), "model", modelID,
							"attempt", windowFixRetries, "max", maxWindowFixRetries,
							"limit", limit, "learned", LearnedContextLimits.Get(modelID), "err", errStr,
						)
						lr.Bus.Publish("loop.window-fix", map[string]any{
							"sessionId": string(sessionID),
							"model":     modelID,
							"attempt":   windowFixRetries,
							"limit":     limit,
						})
						// Drop the empty assistant placeholder (plus anything
						// after it) so the retry starts from a clean tail.
						var anchorID session.MessageID
						if len(messages) > 1 {
							anchorID = messages[len(messages)-2].Info.ID
						}
						if anchorID != "" {
							if err := lr.storeOf(ctx).DeleteMessagesAfter(sessionID, anchorID); err != nil {
								slog.Error("delete empty assistant for window-fix retry", "err", err)
							}
						}
						continue outerLoop
					}
				}
				// Non-transient or retries exhausted: surface the error with full context.
				slog.Error("stream ended with error",
					"session", sessionID, "provider", p.ID(), "model", modelID,
					"text_bytes", currentText.Len(), "reasoning_bytes", currentReasoning.Len(),
					"pending_tool_calls", len(pendingToolCalls),
					"mid_stream_retries", midStreamRetries,
					"err", errStr,
				)
				assistantMsg.Error = &errStr
				finish := "error"
				assistantMsg.Finish = &finish
				lr.storeOf(ctx).UpdateMessage(assistantMsg)
				lr.Bus.Publish("message.updated", assistantMsg)
				return fmt.Errorf("stream error: %s", errStr)
			}
		}

		// Finalize text part: flush any remaining buffered text to DB.
		// If no streaming part was created yet (e.g. model returned text without deltas),
		// create the part now.
		if currentText.Len() > 0 {
			if streamTextPart != nil {
				flushTextPart(true)
			} else {
				textData, _ := json.Marshal(session.TextPartData{Text: currentText.String()})
				textPart := &session.Part{
					ID:        session.PartID(id.NewPartID()),
					MessageID: assistantID,
					SessionID: sessionID,
					Type:      session.PartText,
					Data:      textData,
					CreatedAt: session.Now(),
					UpdatedAt: session.Now(),
				}
				if err := lr.storeOf(ctx).CreatePart(textPart); err != nil {
					slog.Error("create text part", "err", err)
				}
			}
		}

		// Finalize reasoning part: flush any remaining buffered reasoning to DB.
		if currentReasoning.Len() > 0 {
			if streamReasoningPart != nil {
				flushReasoningPart(true)
			} else {
				text := currentReasoning.String()
				const maxReasoningLen = 50_000
				if len(text) > maxReasoningLen {
					text = text[:maxReasoningLen] + "\n... (truncated)"
				}
				reasonData, _ := json.Marshal(session.ReasoningPartData{Text: text})
				reasonPart := &session.Part{
					ID:        session.PartID(id.NewPartID()),
					MessageID: assistantID,
					SessionID: sessionID,
					Type:      session.PartReasoning,
					Data:      reasonData,
					CreatedAt: session.Now(),
					UpdatedAt: session.Now(),
				}
				if err := lr.storeOf(ctx).CreatePart(reasonPart); err != nil {
					slog.Error("create reasoning part", "err", err)
				}
			}
					// 长思考 LLM 摘要已移除（P2：只保留确定性启发式压缩，见 reasoning_compress.go）。
		}

		// Transparent re-issue for corrupted tool-call arguments: a broken
		// upstream stream (gateway/parser mis-assembly around sensitive
		// literals like '<' or backticks) can deliver tool call arguments that
		// are not valid JSON. Nothing has executed yet — tools run after this
		// point — so drop the whole response (text/reasoning/tool parts
		// included; any tool results would otherwise be re-executed) and
		// re-issue the request through a fresh step. The user never sees the
		// rejected call; after bounded retries the executeTool entry guard
		// takes over and reports the bad call back to the model as before.
		if corrupted, badTool := hasInvalidJSONToolArgs(pendingToolCalls); corrupted && ctx.Err() == nil {
			if badArgsRetries < maxBadArgsRetries {
				badArgsRetries++
				backoff := loopRetryBackoff(badArgsRetries)
				slog.Warn("tool call with corrupted JSON arguments, dropping response and re-issuing",
					"session", sessionID, "provider", p.ID(), "model", modelID,
					"tool", badTool, "attempt", badArgsRetries, "max", maxBadArgsRetries,
					"backoff", backoff.String())
				lr.Bus.Publish("loop.bad-args-retry", map[string]any{
					"sessionId":      string(sessionID),
					"tool":           badTool,
					"attempt":        badArgsRetries,
					"maxRetries":     maxBadArgsRetries,
					"backoffSeconds": int(backoff.Seconds()),
				})
				// Drop the corrupted response entirely (message + all parts via
				// CASCADE) so the re-issue starts from a clean tail. Injected
				// steering prompts and earlier history stay untouched.
				if err := lr.storeOf(ctx).DeleteMessagesFrom(sessionID, assistantID); err != nil {
					slog.Error("delete corrupted assistant response for retry",
						"session", sessionID, "err", err)
				}
				select {
				case <-ctx.Done():
					exitReason = "aborted"
					return ctx.Err()
				case <-time.After(backoff):
				}
				continue outerLoop
			}
			slog.Warn("corrupted JSON tool arguments persist after retries, falling back to entry guard",
				"session", sessionID, "tool", badTool, "attempts", badArgsRetries)
		}

		// Mark all pending tool calls as ready when the stream is done.
		// Some providers send finish_reason "stop" alongside tool calls, so we
		// must mark them ready regardless of the reason — otherwise they stay in
		// "pending" forever and the frontend thinks tools are still running.
		if len(pendingToolCalls) > 0 {
			for i := range pendingToolCalls {
				pendingToolCalls[i].Ready = true
			}
		}

		// Detect stream interruption: if the channel closed without a finish event
		// and without any error event, the stream was likely interrupted (network,
		// timeout, etc.). Do NOT default to "stop" — that silently kills long loops.
		if finishReason == "" {
			if ctx.Err() != nil {
				slog.Debug("stream ended after cancellation", "session", sessionID)
				finishReason = "aborted"
			} else if currentText.Len() > 0 || currentReasoning.Len() > 0 || len(pendingToolCalls) > 0 {
				// We received content but no finish signal — stream was interrupted
				slog.Warn("stream ended without finish_reason, treating as error", "session", sessionID, "textLen", currentText.Len(), "reasoningLen", currentReasoning.Len(), "toolCalls", len(pendingToolCalls))
				finishReason = "error"
				errStr := "stream interrupted: LLM connection closed without finish signal"
				assistantMsg.Error = &errStr
			} else {
				// No content and no finish — likely a connection failure
				slog.Warn("stream ended without content or finish_reason", "session", sessionID)
				finishReason = "error"
				errStr := "stream interrupted: no content received"
				assistantMsg.Error = &errStr
			}
		}

		// Zero-content terminal finish: the provider said stop/end_turn but sent
		// no text, no reasoning and no tool calls. Falling through would persist
		// finish="stop" with zero parts — the frontend renders that as「无回复」
		// with no error and no retry button. Re-issue the stream (same safety
		// conditions as the mid-stream retry: nothing was committed), and after
		// bounded retries surface it as a real error the user can retry.
		if assistantMsg.Error == nil && ctx.Err() == nil &&
			finishReason != "" && finishReason != "aborted" &&
			currentText.Len() == 0 && currentReasoning.Len() == 0 && len(pendingToolCalls) == 0 {
			const maxZeroContentRetries = 2
			if zeroContentRetries < maxZeroContentRetries && turnRetryBudget < maxTurnRetryBudget {
				zeroContentRetries++
				turnRetryBudget++
				// Exponential backoff so a gateway that repeatedly returns empty
				// completions doesn't burn retries in a tight loop.
				backoff := loopRetryBackoff(zeroContentRetries)
				slog.Warn("model finished with zero content, re-issuing stream",
					"session", sessionID, "provider", p.ID(), "model", modelID,
					"attempt", zeroContentRetries, "max", maxZeroContentRetries,
					"turnBudget", turnRetryBudget, "backoff", backoff.String(),
					"finish", finishReason)
				select {
				case <-ctx.Done():
					exitReason = "aborted"
					return ctx.Err()
				case <-time.After(backoff):
				}
				goto streamRetry
			}
			slog.Error("model finished with zero content after retries",
				"session", sessionID, "provider", p.ID(), "model", modelID,
				"attempts", zeroContentRetries, "finish", finishReason)
			errStr := "model returned an empty response (no text, no reasoning, no tool calls)"
			assistantMsg.Error = &errStr
			finishReason = "error"
		}
		// 同一 turn 内图片只发一次：本 step 响应被采纳后（有输出且无错误/中断，
		// 排除了会被重发的截断、仅思考、空回复场景）才把本次实际附带的图片记为
		// 已发送，后续 step 起降级为描述/占位（dropSentImages）。
		if assistantMsg.Error == nil && ctx.Err() == nil &&
			finishReason != "aborted" && finishReason != "error" &&
			(currentText.Len() > 0 || len(pendingToolCalls) > 0) {
			sentImages.mark(sentThisStep)
		}
		// 流诊断落盘：写入消息 Metadata，事后排查「无回复/断流」无需抓包。
		assistantMsg.Metadata = &session.MessageMetadata{
			Stream: &session.StreamDiagnostics{
				Events:     len(streamResponseEvents),
				TextChars:  currentText.Len(),
				ReasonChar: currentReasoning.Len(),
				ToolCalls:  len(pendingToolCalls),
				Errors:     streamErrCount,
				Finish:     finishReason,
				DurationMs: time.Since(streamStartTime).Milliseconds(),
			},
		}
		assistantMsg.Finish = &finishReason
		if streamUsage != nil {
			tc := session.TokenCounts{
				Input:      streamUsage.InputTokens,
				Output:     streamUsage.OutputTokens,
				Reasoning:  streamUsage.ReasoningTokens,
				CacheRead:  streamUsage.CacheReadTokens,
				CacheWrite: streamUsage.CacheWriteTokens,
				// CacheRead and CacheWrite are input variants with different pricing;
				// include them so Total reflects all tokens actually consumed.
				Total: streamUsage.InputTokens + streamUsage.CacheReadTokens +
					streamUsage.CacheWriteTokens + streamUsage.OutputTokens,
			}
			assistantMsg.Tokens = &tc
		}
		if err := lr.storeOf(ctx).UpdateMessage(assistantMsg); err != nil {
			slog.Error("update message finish", "err", err)
		}
		lr.Bus.Publish("message.updated", assistantMsg)

		// Debug logger: log LLM response
		if dl != nil && dl.Enabled() {
			llmDuration := time.Since(llmStartTime)
			dl.LLMResponse(dbgReqID, currentText.Len(), len(pendingToolCalls), finishReason, llmDuration)
			dl.LLMResponseDetail(dbgReqID, streamResponseEvents)
			if streamUsage != nil {
				dl.LLMResponseUsage(dbgReqID,
					streamUsage.InputTokens, streamUsage.OutputTokens, streamUsage.ReasoningTokens,
					streamUsage.CacheReadTokens, streamUsage.CacheWriteTokens)
			}
			if assistantMsg.Error != nil {
				dl.LLMError(dbgReqID, fmt.Errorf("%s", *assistantMsg.Error), llmDuration)
			}
		}

		// Reset thinking overflow counter when the model produces actual output
		// (text or tool calls), so retries only count consecutive thinking-only failures.
		if currentText.Len() > 0 || len(pendingToolCalls) > 0 {
			thinkingRetries = 0
			// 思考死循环检测同样只针对连续纯思考阶段：正常输出后清空，
			// 避免长多步任务中跨步骤思考被误判为重复。
			thinkingLoopDetector.Reset()
			// 完整输出（非 length/max_tokens 截断）后同样清零截断重试计数；
			// 截断输出不清零——否则计数器在每轮流尾被清，自动重试退化为无限循环。
			if finishReason != "length" && finishReason != "max_tokens" {
				truncatedRetries = 0
			}
		}

		// Execute ready tool calls: side-effect tools (bash/write/edit) run serially;
		// read-only tools may run in parallel. DB updates stay sequential.
		var readyCalls []pendingToolCall
		for _, tc := range pendingToolCalls {
			if tc.Ready {
				readyCalls = append(readyCalls, tc)
			}
		}
		toolCallsExecuted := len(readyCalls) > 0
		// hasReadyCalls is a snapshot of toolCallsExecuted's original meaning —
		// "this round has ready tool_call Parts that already exist in the DB and
		// therefore MUST be paired with a tool-result message before the turn
		// ends" — kept separate because toolCallsExecuted itself is later
		// overwritten to mean "should we (re-)execute anything this round" by
		// the P0 and P1 guards below. Conflating the two used to make the loop
		// return early (see the `if !toolCallsExecuted` check further down)
		// without ever creating the paired tool-result message, orphaning
		// already-created/-completed tool_call Parts and causing strict
		// OpenAI-compatible providers to reject the very next request with a 400.
		hasReadyCalls := toolCallsExecuted
		// forceStopAfterResults is set by a guard (P0) that wants this turn to
		// end immediately after the paired tool-result message is created,
		// instead of looping back into another LLM call this same turn.
		forceStopAfterResults := false
		// completedByCallID holds final tool states in memory so the LLM-facing
		// tool-result message is built from execution results, not a raced DB read.
		completedByCallID := make(map[string]session.ToolPartData, len(readyCalls))

		// skipReadyCalls 将本轮 ready 调用标记为「已跳过」（error 状态）并写入
		// completedByCallID：这些 Part 不真正执行，但仍需配对 tool-result 消息
		// （见 hasReadyCalls 注释），前端也不能把它们留在 pending/running。
		skipReadyCalls := func(skipMsg string) {
			for _, tc := range readyCalls {
				part, perr := lr.storeOf(ctx).GetPart(tc.PartID)
				if perr != nil || part == nil {
					continue
				}
				toolData := session.ToolPartData{
					Tool:   tc.Name,
					CallID: tc.CallID,
					State: session.ToolState{
						Status: session.ToolError,
						Input:  safeToolInput(tc.Input),
						Error:  &skipMsg,
						Title:  &tc.Name,
						Time:   toolDataStateTime(part),
					},
				}
				completedByCallID[tc.CallID] = toolData
				updatedData, merr := json.Marshal(toolData)
				if merr != nil || len(updatedData) == 0 {
					slog.Error("marshal skipped tool part", "err", merr, "tool", tc.Name, "callId", tc.CallID)
					continue
				}
				part.Data = updatedData
				part.UpdatedAt = session.Now()
				lr.storeOf(ctx).UpdatePart(part)
				lr.Bus.Publish("message.part.updated", session.PartUpdatedEvent{
					MessageID: string(assistantID),
					SessionID: string(sessionID),
					PartID:    string(part.ID),
					FullPart:  part,
				})
			}
		}

		// P0: Reset consecutive tool call counter when model produces plain text.
		if !toolCallsExecuted {
			consecutiveToolCalls = 0
			// P1: Also reset duplicate tracking on natural break.
			lastToolFingerprint = ""
			lastToolCallCount = 0
			// 工具死循环跟踪同样在自然断点清零。
			toolLoopDetector.Reset()
		}

		// P0: Guard — if consecutive tool calls exceed limit, inject a force-stop hint
		// by marking toolCallsExecuted=false so the loop breaks this round.
		if toolCallsExecuted && consecutiveToolCalls >= MaxConsecutiveToolCalls {
			slog.Warn("P0: consecutive tool call limit reached, forcing loop break",
				"session", sessionID, "consecutive", consecutiveToolCalls, "limit", MaxConsecutiveToolCalls)
			lr.Bus.Publish("loop.tool-guard", map[string]any{
				"sessionId":   string(sessionID),
				"guard":       "P0_consecutive_limit",
				"consecutive": consecutiveToolCalls,
				"limit":       MaxConsecutiveToolCalls,
			})
			// Inject hint text into the assistant message so the model sees it.
			assistantMsg.Error = nil
			if err := lr.storeOf(ctx).UpdateMessage(assistantMsg); err == nil {
				lr.Bus.Publish("message.updated", assistantMsg)
			}
			// Store the hint as a text part on the tool result message.
			hintPart := &session.Part{
				ID:        session.PartID(id.NewPartID()),
				MessageID: assistantID,
				SessionID: sessionID,
				Type:      session.PartText,
				Data:      mustMarshalJSON(session.TextPartData{Text: "⚠️ 工具连续调用已达上限（" + fmt.Sprintf("%d", MaxConsecutiveToolCalls) + " 轮）。请立即基于已有信息进行总结回复，不要再调用任何工具。"}),
				CreatedAt: session.Now(),
				UpdatedAt: session.Now(),
			}
			if err := lr.storeOf(ctx).CreatePart(hintPart); err != nil {
				slog.Error("create P0 hint part", "err", err)
			}
			// Resolve this round's ready calls as skipped (not executed) rather
			// than leaving their Parts stuck at Status=Pending forever: they
			// still need a paired tool-result message (see hasReadyCalls above),
			// and the frontend must not show them as perpetually "running".
			skipReadyCalls("工具调用已跳过：单轮工具调用次数达到上限")
			toolCallsExecuted = false
			forceStopAfterResults = true
			finishReason = "stop"
		}

		if toolCallsExecuted {
			// Whole-call-set fingerprint for the consecutive-same-set guard.
			fp := buildToolCallsFingerprint(readyCalls)
			if fp == lastToolFingerprint && fp != "" {
				lastToolCallCount++
			} else {
				lastToolFingerprint = fp
				lastToolCallCount = 1
			}

			// 工具死循环检测：同名同参连续多轮 / 整轮同名且参数不再变化（打转）即中断任务。
			// 本轮调用不执行（前几轮已执行过同样的调用），标记为跳过并保留
			// tool_call/tool_result 配对，避免孤儿 tool_call 触发 provider 400。
			if looping, reason := toolLoopDetector.Observe(readyCalls); looping {
				slog.Warn("tool dead loop detected, interrupting task",
					"session", sessionID, "reason", reason)
				lr.Bus.Publish("loop.tool-guard", map[string]any{
					"sessionId": string(sessionID),
					"guard":     "P5_tool_dead_loop",
					"reason":    reason,
				})
				loopErr := fmt.Sprintf("检测到工具调用死循环（%s），已中断任务。", reason)
				skipReadyCalls("工具调用已跳过：检测到重复调用死循环")
				toolCallsExecuted = false
				forceStopAfterResults = true
				finishReason = "error"
				assistantMsg.Error = &loopErr
				if err := lr.storeOf(ctx).UpdateMessage(assistantMsg); err != nil {
					slog.Error("update message for tool loop interrupt", "err", err)
				}
				lr.Bus.Publish("message.updated", assistantMsg)
			}
		}

		if toolCallsExecuted {
			var serialCalls, parallelCalls []pendingToolCall
			for _, tc := range readyCalls {
				if tool.NeedsSerialExecution(tc.Name, tc.Input, toolsReg, lr.Tools) {
					serialCalls = append(serialCalls, tc)
				} else {
					parallelCalls = append(parallelCalls, tc)
				}
			}
			if len(parallelCalls) > 1 {
				slog.Debug("executing tool calls in parallel", "session", sessionID, "count", len(parallelCalls), "tools", toolNames(parallelCalls))
			}
			if len(serialCalls) > 0 {
				slog.Debug("executing side-effect tools serially", "session", sessionID, "count", len(serialCalls), "tools", toolNames(serialCalls))
			}
			if ctx.Err() != nil {
				slog.Debug("agent loop cancelled before tool execution", "session", sessionID)
				exitReason = "aborted"
				return ctx.Err()
			}

			type toolExecInfo struct {
				tc     pendingToolCall
				result tool.Result
				err    error
			}

			execInfos := make([]toolExecInfo, len(readyCalls))
			callIndex := make(map[string]int, len(readyCalls))
			for i, tc := range readyCalls {
				execInfos[i].tc = tc
				callIndex[tc.CallID] = i
			}

			markToolRunning := func(tc pendingToolCall) {
				part, _ := lr.storeOf(ctx).GetPart(tc.PartID)
				if part == nil {
					return
				}
				var toolData session.ToolPartData
				if err := json.Unmarshal(part.Data, &toolData); err != nil {
					// Unreadable (e.g. previously persisted nil) part data: rebuild
					// below rather than persisting a zero ToolPartData, which would
					// permanently wipe Tool/CallID from the DB.
					slog.Warn("tool part data unreadable, rebuilding", "part", part.ID, "err", err)
					toolData = session.ToolPartData{}
				}
				// Re-assert identity so no round-trip can drop it.
				toolData.Tool = tc.Name
				toolData.CallID = tc.CallID
				// Preserve existing metadata so ask_user markers (question, options,
				// deadline, etc.) survive the transition from pending → running.
				// Without this, a polling fetch between markToolRunning and
				// tctx.Metadata would see status=running but no ask_user metadata,
				// causing the frontend choice panel to disappear.
				toolData.State = session.ToolState{
					Status: session.ToolRunning,
					// Use the fully accumulated call input (tc.Input) rather than the
					// stale part value: the part was created from the first streamed
					// arguments fragment only, so its input is usually still "{}" here.
					// Without this the UI cannot show what the tool is running (e.g. a
					// long bash script) while the call is in flight.
					Input:    safeToolInput(tc.Input),
					Title:    &tc.Name,
					Metadata: toolData.State.Metadata,
					Time: session.ToolTime{
						Start: session.Now(),
					},
				}
				updatedData, err := json.Marshal(toolData)
				if err != nil || len(updatedData) == 0 {
					slog.Error("marshal running tool part", "err", err, "tool", tc.Name, "callId", tc.CallID)
					return
				}
				part.Data = updatedData
				part.UpdatedAt = session.Now()
				lr.storeOf(ctx).UpdatePart(part)
				lr.Bus.Publish("message.part.updated", session.PartUpdatedEvent{
					MessageID: string(assistantID),
					SessionID: string(sessionID),
					PartID:    string(part.ID),
					FullPart:  part,
				})
			}

			runOne := func(tc pendingToolCall) (tool.Result, error) {
				// Per-call cancel context: the tool-cancel API can stop just this
				// call (e.g. the bash stop button) without aborting the whole loop.
				// Parent ctx cancellation (session abort) still propagates and kills
				// the tool's process tree.
				toolCtx := ctx
				if lr.ToolCalls != nil {
					var cancel context.CancelFunc
					toolCtx, cancel = context.WithCancel(ctx)
					defer lr.ToolCalls.Register(string(sessionID), tc.CallID, cancel)()
				}
				return lr.executeTool(toolCtx, sessionID, assistantID, tc, agent, workDir, dataDir, modelSupportsImages, modelID)
			}

			for _, tc := range serialCalls {
				markToolRunning(tc)
				idx := callIndex[tc.CallID]
				func() {
					defer func() {
						if r := recover(); r != nil {
							slog.Error("tool panicked (serial)", "tool", tc.Name, "session", sessionID, "panic", r)
							execInfos[idx].err = fmt.Errorf("工具 %s 内部错误: %v", tc.Name, r)
						}
					}()
					execInfos[idx].result, execInfos[idx].err = runOne(tc)
				}()
			}

			if len(parallelCalls) > 0 {
				for _, tc := range parallelCalls {
					markToolRunning(tc)
				}
				var wg sync.WaitGroup
				for _, tc := range parallelCalls {
					wg.Add(1)
					go func(tc pendingToolCall) {
						defer wg.Done()
						idx := callIndex[tc.CallID]
						defer func() {
							if r := recover(); r != nil {
								slog.Error("tool panicked", "tool", tc.Name, "session", sessionID, "panic", r)
								execInfos[idx].err = fmt.Errorf("工具 %s 内部错误: %v", tc.Name, r)
							}
						}()
						execInfos[idx].result, execInfos[idx].err = runOne(tc)
					}(tc)
				}
				wg.Wait()
			}

			for _, info := range execInfos {
				tc := info.tc
				part, perr := lr.storeOf(ctx).GetPart(tc.PartID)
				if perr != nil {
					slog.Error("get tool part", "err", perr)
					continue
				}
				if part == nil {
					slog.Error("tool part not found", "partId", tc.PartID)
					continue
				}

				var toolData session.ToolPartData
				if err := json.Unmarshal(part.Data, &toolData); err != nil {
					// Unreadable (e.g. previously persisted nil) part data: rebuild
					// from the in-memory call instead of skipping, so the completed
					// state below still self-heals Tool/CallID into the DB.
					slog.Warn("unmarshal tool data, rebuilding", "part", part.ID, "err", err)
					toolData = session.ToolPartData{}
				}
				// Re-assert identity so no round-trip can drop it.
				toolData.Tool = tc.Name
				toolData.CallID = tc.CallID

				if info.err != nil {
					errStr := info.err.Error()
					toolData.State = session.ToolState{
						Status: session.ToolError,
						Input:  safeToolInput(tc.Input),
						Error:  &errStr,
						Title:  &tc.Name,
						Time:   toolData.State.Time,
					}
				} else {
					toolData.State = session.ToolState{
						Status:   session.ToolCompleted,
						Input:    safeToolInput(tc.Input),
						Output:   &info.result.Output,
						Title:    &info.result.Title,
						Metadata: mustMarshal(info.result.Metadata),
						Time: session.ToolTime{
							Start: toolData.State.Time.Start,
							End:   session.Now(),
						},
					}
					if info.result.Image != nil {
						// 图片统一压缩后再落库/发送；模型不支持视觉则丢弃并补文字说明。
						if modelSupportsImages {
							data, mt := imageutil.CompressBase64(info.result.Image.Data, info.result.Image.MediaType)
							toolData.State.Image = &session.ToolImage{
								MediaType: mt,
								Data:      data,
							}
						} else {
							if toolData.State.Output != nil {
								out := *toolData.State.Output + fmt.Sprintf("\n[图片附件（%s）已省略：当前模型不支持图片输入]", info.result.Image.MediaType)
								toolData.State.Output = &out
							}
						}
					}
				}

				completedByCallID[tc.CallID] = toolData

				// Debug logger: log tool call result
				if dl != nil && dl.Enabled() {
					var toolDur time.Duration
					if toolData.State.Time.Start > 0 && toolData.State.Time.End > 0 {
						toolDur = time.Duration(toolData.State.Time.End-toolData.State.Time.Start) * time.Millisecond
					}
					output := ""
					if toolData.State.Output != nil {
						output = *toolData.State.Output
					}
					errStr := ""
					if toolData.State.Error != nil {
						errStr = *toolData.State.Error
					}
					dl.ToolCall(tc.CallID, tc.Name, tc.Input, output, errStr, toolDur)
				}

				updatedData, merr := json.Marshal(toolData)
				if merr != nil || len(updatedData) == 0 {
					slog.Error("marshal completed tool part", "err", merr, "tool", tc.Name, "callId", tc.CallID)
				} else {
					part.Data = updatedData
					part.UpdatedAt = session.Now()
					// Persist synchronously so UI and subsequent reads see completed output.
					// Creating the LLM tool-result message below uses completedByCallID (not DB).
					if err := lr.storeOf(ctx).UpdatePart(part); err != nil {
						slog.Error("update tool part", "err", err)
					}
				}
				lr.Bus.Publish("message.part.updated", session.PartUpdatedEvent{
					MessageID: string(assistantID),
					SessionID: string(sessionID),
					PartID:    string(part.ID),
					FullPart:  part,
				})
			}

			// If context was cancelled during execution, bail out now. The
			// tool-result message must not be created — it would contain
			// partial/missing outputs for unexecuted tool calls.
			if ctx.Err() != nil {
				slog.Debug("agent loop cancelled after tool execution", "session", sessionID)
				exitReason = "aborted"
				return ctx.Err()
			}
		}

		// P0+P2: Track tool call stats after execution.
		if toolCallsExecuted {
			consecutiveToolCalls++

			// P2: Track per-tool consecutive failures.
			var failedTools []string
			for _, tc := range readyCalls {
				info, ok := completedByCallID[tc.CallID]
				if !ok {
					continue
				}
				if info.State.Status == session.ToolError {
					toolConsecutiveFailures[tc.Name]++
					if toolConsecutiveFailures[tc.Name] >= MaxToolConsecutiveFailures {
						failedTools = append(failedTools, tc.Name)
					}
				} else {
					// Success resets the failure counter for this tool.
					toolConsecutiveFailures[tc.Name] = 0
				}
			}
			// P2: Inject hint for tools that have hit the failure threshold.
			if len(failedTools) > 0 {
				uniqueTools := dedupStrings(failedTools)
				hint := fmt.Sprintf("⚠️ 以下工具连续失败 %d 次，可能不可用，请跳过这些工具直接继续：[%s]",
					MaxToolConsecutiveFailures, strings.Join(uniqueTools, ", "))
				slog.Warn("P2: consecutive tool failure threshold reached",
					"session", sessionID, "tools", uniqueTools, "limit", MaxToolConsecutiveFailures)
				lr.Bus.Publish("loop.tool-guard", map[string]any{
					"sessionId": string(sessionID),
					"guard":     "P2_consecutive_failure",
					"tools":     uniqueTools,
					"limit":     MaxToolConsecutiveFailures,
				})
				hintPart := &session.Part{
					ID:        session.PartID(id.NewPartID()),
					MessageID: assistantID,
					SessionID: sessionID,
					Type:      session.PartText,
					Data:      mustMarshalJSON(session.TextPartData{Text: hint}),
					CreatedAt: session.Now(),
					UpdatedAt: session.Now(),
				}
				if err := lr.storeOf(ctx).CreatePart(hintPart); err != nil {
					slog.Error("create P2 hint part", "err", err)
				}
			}
		}

		// If tool calls were ready this round, always create the paired
		// tool-result message and continue the loop regardless of finish_reason
		// — some providers send "stop" even alongside tool calls. Gate on
		// hasReadyCalls (not the possibly-since-mutated toolCallsExecuted): even
		// when P0/P1 skip (re-)execution, any ready call's Part already exists
		// in the DB and must be paired with a tool-result message below, or the
		// next request's history contains an orphaned tool_call.
		if !hasReadyCalls {
			slog.Debug("agent loop complete", "session", sessionID, "steps", step, "reason", finishReason)
			exitReason = finishReason
			flushMemory(true)
			return nil
		}

		// Create a user message with tool results so the next LLM iteration sees them.
		// Use in-memory completedByCallID — do not re-read assistant parts from DB,
		// which previously raced with async UpdatePart and could persist empty outputs.
		toolResultID := session.MessageID(id.NewMessageID())
		toolResultMsg := &session.MessageInfo{
			ID:        toolResultID,
			SessionID: sessionID,
			Role:      session.RoleUser,
			ParentID:  &assistantID,
			CreatedAt: session.Now(),
		}
		if err := lr.storeOf(ctx).CreateMessage(toolResultMsg); err != nil {
			slog.Error("create tool result message", "err", err)
		} else {
			for _, tc := range pendingToolCalls {
				if !tc.Ready {
					continue
				}
				toolData, ok := completedByCallID[tc.CallID]
				if !ok {
					slog.Error("missing completed tool result", "callId", tc.CallID, "tool", tc.Name)
					continue
				}
				resultData, merr := json.Marshal(session.ToolPartData{
					Tool:   tc.Name,
					CallID: tc.CallID,
					State:  toolData.State,
				})
				if merr != nil || len(resultData) == 0 {
					slog.Error("marshal tool result part, using fallback", "err", merr, "tool", tc.Name, "callId", tc.CallID)
					resultData = []byte(`{"tool":` + strconv.Quote(tc.Name) + `,"callId":` + strconv.Quote(tc.CallID) +
						`,"state":{"status":"completed","input":{}}}`)
				}
				resultPart := &session.Part{
					ID:        session.PartID(id.NewPartID()),
					MessageID: toolResultID,
					SessionID: sessionID,
					Type:      session.PartTool,
					Data:      resultData,
					CreatedAt: session.Now(),
					UpdatedAt: session.Now(),
				}
				if err := lr.storeOf(ctx).CreatePart(resultPart); err != nil {
					slog.Error("create tool result part", "err", err)
				}
			}
			lr.Bus.Publish("message.updated", toolResultMsg)
		}

		// A guard (P0) already forced finishReason="stop" and wants this turn
		// to end now that the paired tool-result message exists, rather than
		// looping back into another LLM call this same turn.
		if forceStopAfterResults {
			slog.Debug("agent loop stopping after guard force-stop", "session", sessionID, "steps", step, "reason", finishReason)
			exitReason = finishReason
			flushMemory(true)
			return nil
		}
	}

	// Reached MaxSteps with tool calls still pending — treat as stop.
	exitReason = "stop"
	flushMemory(true)
	return nil
}

// writeMemory extracts the last conversation turn and persists it via memory_add.
// chatProvider/chatModel are the session's resolved LLM — memory synthesis uses
// the same model the user is chatting with, captured here at dispatch time.
func (lr *LoopRunner) writeMemory(ctx context.Context, sessionID session.SessionID, chatProvider provider.Provider, chatModel string) {
	messages, err := lr.storeOf(ctx).GetMessages(sessionID, "", 1000)
	if err != nil {
		slog.Warn("writeMemory: failed to load messages", "err", err)
		return
	}

	// The current turn starts at its first text user message (turn boundary
	// aware). Mid-run injected steering prompts belong to the same turn, so
	// collect every text user message in the turn — the original task and later
	// additions — as the question of the memory entry.
	turnStartIdx := findCompletedTurnStartIndex(messages)
	if turnStartIdx < 0 {
		slog.Debug("writeMemory: no user text found, skipping")
		return
	}
	var userTexts []string
	for i := turnStartIdx; i < len(messages); i++ {
		if messages[i].Info.Role != session.RoleUser {
			continue
		}
		for _, p := range messages[i].Parts {
			if p.Type == session.PartText {
				var data session.TextPartData
				if json.Unmarshal(p.Data, &data) == nil && data.Text != "" {
					userTexts = append(userTexts, data.Text)
				}
			}
		}
	}
	userText := strings.Join(userTexts, "\n\n")
	if userText == "" {
		slog.Debug("writeMemory: no user text found, skipping")
		return
	}

	// Build response trace from assistant messages after the user message
	responseText := buildTurnResponse(messages, turnStartIdx)
	if responseText == "" {
		slog.Debug("writeMemory: no response text, skipping")
		return
	}

	slog.Debug("writeMemory: persisting turn", "session", sessionID, "questionLen", len(userText), "responseLen", len(responseText))
	var chat memory.ChatClient
	if chatProvider != nil {
		chat = memory.NewChatClient(chatProvider, chatModel)
	}
	if mem := lr.memoryOf(ctx); mem != nil {
		mem.WriteMemory(ctx, string(sessionID), userText, responseText, chat)
	}
}

// buildTurnResponse serializes all assistant messages after a given user message
// into a structured text trace (tool calls, results, text).
func buildTurnResponse(messages []*session.MessageWithParts, userMsgIdx int) string {
	var b strings.Builder
	for i := userMsgIdx + 1; i < len(messages); i++ {
		m := messages[i]
		if m.Info.Role == session.RoleAssistant {
			fmt.Fprintf(&b, "--- Assistant iteration ---\n")
			for _, p := range m.Parts {
				switch p.Type {
				case session.PartText:
					var data session.TextPartData
					if json.Unmarshal(p.Data, &data) == nil && data.Text != "" {
						fmt.Fprintf(&b, "Text: %s\n", data.Text)
					}
				case session.PartTool:
					var data session.ToolPartData
					if json.Unmarshal(p.Data, &data) == nil {
						status := string(data.State.Status)
						fmt.Fprintf(&b, "Tool: %s (%s)\n", data.Tool, status)
						if data.State.Input != nil {
							fmt.Fprintf(&b, "  Input: %s\n", string(data.State.Input))
						}
						if data.State.Output != nil {
							output := *data.State.Output
							if len(output) > 500 {
								output = output[:500] + "..."
							}
							fmt.Fprintf(&b, "  Output: %s\n", output)
						}
						if data.State.Error != nil {
							fmt.Fprintf(&b, "  Error: %s\n", *data.State.Error)
						}
					}
				case session.PartReasoning:
					// Skip reasoning parts — not stored in knowledge graph.
					// Reasoning is ephemeral and should not pollute long-term memory.
				}
			}
		}
	}
	return b.String()
}

// probeImageTimeout bounds the one-time capability probe so a slow/unreachable
// provider can't stall the first turn for long.
const probeImageTimeout = 15 * time.Second

// MaxConsecutiveToolCalls (P0) limits the total number of consecutive tool call
// rounds without a plain assistant text response. When exceeded, the loop injects
// a system hint telling the model to summarize and stop, preventing infinite tool loops.
// Lowered from 1000 to 150 to catch runaway loops earlier, especially for models
// with thinking disabled (e.g. mimo-v2.6-flash) where long tool chains cause context
// loss and repeated identical calls. Raised to 300 to allow longer legitimate tool
// chains while still bounding runaway loops.
const MaxConsecutiveToolCalls = 300

// MaxToolConsecutiveFailures (P2) is the per-tool consecutive failure threshold.
// After this many failures in a row for the same tool, the loop injects a hint
// telling the model the tool is unavailable and to proceed without it.
const MaxToolConsecutiveFailures = 3

// MaxToolCallsPerResponse (P3) limits how many tool calls a single model
// response may start. Degraded models (e.g. mimo-2.6-flash) can flood one
// response with hundreds of empty-argument duplicate calls (observed: 263 calls
// in one response); excess calls are dropped at the stream-receive stage before
// any tool part is created or executed.
const MaxToolCallsPerResponse = 20

// toolCallAdmission (P3) enforces a hard cap on the number of tool calls a
// single model response may start, defending against a degenerate model
// flooding one response with hundreds of calls.
//
// It intentionally does NOT dedup by argument content: EventToolCallStart
// fires before EventToolCallDelta has streamed the arguments in, so a call's
// input at admission time is almost always empty regardless of what it will
// end up being. Rejecting a second same-named call because both looked
// "empty" at Start time drops legitimate calls (e.g. two distinct bash
// commands in one turn) — the model never sees a result, retries, and the
// per-tool failure counter (P2) eventually disables the tool. Real
// duplicate-argument detection is intentionally left out: every admitted
// call executes for real.
type toolCallAdmission struct {
	maxPerResponse int
	seen           int
}

func newToolCallAdmission(max int) *toolCallAdmission {
	return &toolCallAdmission{maxPerResponse: max}
}

// allow reports whether the tool call should be admitted. When rejected,
// reason is a short non-empty explanation.
func (a *toolCallAdmission) allow() (bool, string) {
	if a.maxPerResponse > 0 && a.seen >= a.maxPerResponse {
		return false, fmt.Sprintf("单次响应 tool_call 数量超过上限 %d", a.maxPerResponse)
	}
	a.seen++
	return true, ""
}

// thinkingRetryBackoff returns the sleep duration before a thinking-overflow retry.
// Exponential backoff: 5s → 10s → 15s → 20s → 25s → 30s (capped at 30s).
func thinkingRetryBackoff(attempt int) time.Duration {
	base := 5 * time.Second
	maxDur := 30 * time.Second
	d := base * time.Duration(1<<max(0, attempt-1))
	if d > maxDur {
		d = maxDur
	}
	return d
}

// loopRetryBackoff returns exponential backoff for stream chat retries: 5s → … → 30s capped.
func loopRetryBackoff(attempt int) time.Duration {
	base := 5 * time.Second
	maxDur := 30 * time.Second
	d := base * time.Duration(1<<max(0, attempt-1))
	if d > maxDur {
		d = maxDur
	}
	return d
}

// resolveImageSupport determines whether modelID accepts image input, in order:
//  1. a persisted capability record (probed once, permanent until manual refresh);
//  2. the static catalog for OpenAI, which is authoritative (no probe);
//  3. a one-time live probe for dynamic providers (e.g. OpenRouter), cached on success;
//  4. the name heuristic as a last resort when the probe is inconclusive (not cached).
func (lr *LoopRunner) resolveImageSupport(ctx context.Context, p provider.Provider, modelID string) bool {
	if modelID == "" || p == nil {
		return false
	}

	// Use GlobalDB for model capability: these are user-level cached probe
	// results shared across all projects, consistent with config_routes.go.
	database := lr.GlobalDB
	if database == nil {
		return lr.Registry.ModelSupportsImages(modelID)
	}

	if cap, ok, err := session.GetModelCapability(database, modelID); err == nil && ok {
		return cap.SupportsImages
	}

	// OpenAI ships a curated catalog with known capabilities — trust it directly
	// rather than spending a probe call. Dynamic providers fall through.
	switch p.ID() {
	case "openai":
		return lr.Registry.ModelSupportsImages(modelID)
	}

	pctx, cancel := context.WithTimeout(ctx, probeImageTimeout)
	defer cancel()
	supports, definitive, err := provider.ProbeImageSupport(pctx, p, modelID)
	if err != nil || !definitive {
		slog.Warn("image-support probe inconclusive; using name heuristic",
			"model", modelID, "err", err)
		return lr.Registry.ModelSupportsImages(modelID)
	}

	if serr := session.SetModelCapability(database, &session.ModelCapability{
		ModelID:        modelID,
		SupportsImages: supports,
		ProbedAt:       session.Now(),
	}); serr != nil {
		slog.Warn("failed to persist model capability", "model", modelID, "err", serr)
	}
	slog.Debug("probed model image support", "model", modelID, "supportsImages", supports)
	return supports
}

func (lr *LoopRunner) resolveMCP(ctx context.Context, workDir string) mcp.MetaProvider {
	if lr.MCPFor != nil {
		return lr.MCPFor(ctx, workDir)
	}
	return lr.MCP
}

// injectQueuedPrompts converts queued prompts marked for immediate injection
// (queue "send now") into user messages so the running agent picks them up at
// the next safe point — Claude-style steering that inserts input into the
// current turn instead of aborting it. Returns the created messages so the
// caller can append them to the in-memory history slice.
func (lr *LoopRunner) injectQueuedPrompts(ctx context.Context, sessionID session.SessionID) []*session.MessageWithParts {
	store := lr.storeOf(ctx)
	items, err := store.TakeInjectNowPrompts(sessionID)
	if err != nil {
		slog.Warn("take inject-now prompts failed", "session", sessionID, "err", err)
		return nil
	}
	var injected []*session.MessageWithParts
	for _, item := range items {
		agentName := item.Agent
		if agentName == "" {
			agentName = "build"
		}
		msg, err := store.CreateUserMessage(sessionID, agentName, item.Content, item.Files)
		if err != nil {
			slog.Error("inject queued prompt: create user message failed", "session", sessionID, "err", err)
			// Re-enqueue (keeping the mark) so the item is not lost.
			item.ID = ""
			item.InjectNow = true
			if reErr := store.EnqueuePrompt(item); reErr != nil {
				slog.Error("inject queued prompt: re-enqueue failed", "session", sessionID, "err", reErr)
			}
			continue
		}
		lr.Bus.Publish("message.updated", &msg.Info)
		injected = append(injected, msg)
	}
	if len(injected) > 0 {
		lr.Bus.Publish("prompt_queue.updated", map[string]string{
			"sessionId": string(sessionID),
		})
	}
	return injected
}

func (lr *LoopRunner) executeTool(ctx context.Context, sessionID session.SessionID, messageID session.MessageID, tc pendingToolCall, a Agent, workDir, dataDir string, modelSupportsImages bool, model string) (tool.Result, error) {
	// 入口防御：工具参数必须是合法 JSON。上游（vLLM、llama.cpp server 等）的
	// XML tool-call parser 误解析出的凭空调用、或流式拼接损坏，其参数几乎必然
	// 是文本碎片而非合法 JSON。此前 safeToolInput 会把非法参数降级为 {} 继续
	// 执行，等于以空参数莫名执行工具；这里拒绝执行并回传错误，让模型重新发起
	// 参数正确的调用。（历史回传的危险标签转义已移除：转义/实体在管道中会被
	// 解码回原形不可靠，且工具参数路径无法覆盖，本防御是唯一可靠拦截点。）
	if len(tc.Input) > 0 && !json.Valid(tc.Input) {
		slog.Warn("rejecting tool call with invalid JSON input",
			"tool", tc.Name, "session", sessionID, "inputLen", len(tc.Input))
		return tool.Result{}, fmt.Errorf("tool %s 的参数不是合法 JSON，已拒绝执行（疑似上游误解析或流式拼接损坏），请重新发起参数正确的调用", tc.Name)
	}

	toolName := tool.CanonicalName(tc.Name)

	// Reject tools not in the agent's allowed list — guards against prompt injection
	// or a misbehaving model calling tools it was never offered. MCP tools are
	// no longer injected by name; they go through the built-in "mcp" gateway
	// tool, so every tool call here is a static, agent-listed tool.
	if err := authorizeToolCall(a, toolName, false); err != nil {
		slog.Warn("agent called disallowed tool, rejecting", "agent", a.ID, "tool", tc.Name, "canonical", toolName)
		return tool.Result{Output: err.Error()}, nil
	}

	// Try built-in tools (workspace registry, then global extras like browser_search).
	toolsReg := lr.toolsOf(ctx)
	if toolsReg == nil {
		toolsReg = lr.Tools
	}
	var t tool.ToolDef
	t = tool.ResolveFromRegistries(toolName, toolsReg, lr.Tools)
	if t != nil {
		slog.Debug("executing built-in tool", "tool", t.ID(), "requested", tc.Name)
		tctx := tool.Context{
			SessionID:           sessionID,
			MessageID:           messageID,
			Agent:               a.ID,
			CallID:              tc.CallID,
			Ctx:                 ctx,
			SessionDir:          workDir,
			ProjectDir:          dataDir,
			ModelSupportsImages: modelSupportsImages,
			Model:               model,
		}
		partID := tc.PartID
		assistantMsgID := messageID
		sessID := sessionID
		tctx.Metadata = func(meta tool.MetadataUpdate) error {
			store := lr.storeOf(ctx)
			if store == nil {
				return fmt.Errorf("store unavailable")
			}
			part, err := store.GetPart(partID)
			if err != nil || part == nil {
				return fmt.Errorf("tool part not found")
			}
			var toolData session.ToolPartData
			if err := json.Unmarshal(part.Data, &toolData); err != nil {
				// Unreadable part data: rebuild instead of failing, so this update
				// still self-heals Tool/CallID into the DB.
				slog.Warn("metadata update: unreadable tool part, rebuilding", "part", partID, "err", err)
				toolData = session.ToolPartData{}
			}
			toolData.Tool = tc.Name
			toolData.CallID = tc.CallID
			title := meta.Title
			if title == "" && toolData.State.Title != nil {
				title = *toolData.State.Title
			}
			if title == "" {
				title = tc.Name
			}
			metaJSON, _ := json.Marshal(meta.Metadata)
			toolData.State.Status = session.ToolRunning
			toolData.State.Title = &title
			if len(meta.Metadata) > 0 {
				toolData.State.Metadata = metaJSON
			}
			updated, merr := json.Marshal(toolData)
			if merr != nil || len(updated) == 0 {
				return merr
			}
			part.Data = updated
			part.UpdatedAt = session.Now()
			partCopy := *part
			askUserWaiting := shouldPublishAskUserWaiting(toolName)
			callID := tc.CallID
			publishMeta := func() {
				if err := store.UpdatePart(&partCopy); err != nil {
					slog.Warn("metadata update part failed", "err", err)
					return
				}
				if lr.Bus == nil {
					return
				}
				lr.Bus.Publish("message.part.updated", session.PartUpdatedEvent{
					MessageID: string(assistantMsgID),
					SessionID: string(sessID),
					PartID:    string(partCopy.ID),
					FullPart:  &partCopy,
				})
				if askUserWaiting {
					lr.Bus.Publish("ask_user.waiting", map[string]string{
						"sessionId": string(sessID),
						"callId":    callID,
						"partId":    string(partCopy.ID),
					})
				}
			}
			// ask_user blocks immediately after this; persist metadata synchronously so
			// Plan/Chat UI can render the choice panel before Wait().
			if askUserWaiting {
				publishMeta()
				return nil
			}
			go publishMeta()
			return nil
		}
		result, err := t.Execute(ctx, tc.Input, tctx)
		if err == nil && (t.ID() == "submit_plan" || t.ID() == "edit_plan") {
			lr.notifyPlanDraftSaved(dataDir, sessionID)
		}
		return result, err
	}

	slog.Warn("unknown tool requested", "tool", tc.Name)
	avail := make([]string, 0, len(a.Tools))
	avail = append(avail, a.Tools...)
	sort.Strings(avail)
	return tool.Result{}, fmt.Errorf("unknown tool: %s；可用工具：%s", tc.Name, strings.Join(avail, ", "))
}

func (lr *LoopRunner) notifyPlanDraftSaved(workDir string, sessionID session.SessionID) {
	if lr.PlanStoreFor == nil {
		return
	}
	ps := lr.PlanStoreFor(workDir)
	if ps == nil {
		return
	}
	p, err := ps.GetBySessionID(string(sessionID))
	if err != nil || p == nil {
		slog.Warn("submit_plan: plan lookup failed", "session", sessionID, "err", err)
		return
	}
	if lr.PlanSyncFor != nil {
		lr.PlanSyncFor(workDir, p)
	}
	if lr.Bus != nil {
		lr.Bus.Publish("plan.updated", p)
	}
}

type pendingToolCall struct {
	CallID string
	Name   string
	Input  json.RawMessage
	Ready  bool
	PartID session.PartID
}

// hasInvalidJSONToolArgs reports whether any pending tool call carries
// arguments that are not valid JSON (stream-assembly corruption), returning
// the first offending tool name for logging. Empty arguments are allowed —
// some tools legitimately take no input.
func hasInvalidJSONToolArgs(calls []pendingToolCall) (bool, string) {
	for _, tc := range calls {
		if len(tc.Input) > 0 && !json.Valid(tc.Input) {
			return true, tc.Name
		}
	}
	return false, ""
}

// toolNames returns the names of all tool calls for logging.
func toolNames(calls []pendingToolCall) []string {
	names := make([]string, len(calls))
	for i, tc := range calls {
		names[i] = tc.Name
	}
	return names
}

// buildToolCallsFingerprint creates a composite fingerprint for a set of tool calls
// (name + canonical input) to detect repeated identical calls (P1).
func buildToolCallsFingerprint(calls []pendingToolCall) string {
	var b strings.Builder
	for _, tc := range calls {
		b.WriteString(tc.Name)
		b.WriteByte(':')
		// Normalize input: trim whitespace from JSON to avoid cosmetic differences.
		b.WriteString(strings.TrimSpace(string(tc.Input)))
		b.WriteByte('|')
	}
	return b.String()
}

// safeToolInput guards against malformed streamed tool arguments. Providers may
// split arguments across SSE chunks or resend fragments, and accumulating them
// can leave an invalid JSON payload. json.Marshal of a ToolPartData containing
// an invalid json.RawMessage fails — and the old `toolData, _ := json.Marshal(...)`
// pattern then persisted a nil part.Data, after which the next unmarshal silently
// produced a zero ToolPartData and wiped Tool/CallID from the DB (causing
// "Cannot have 2 or more assistant messages at the end of the list" 400s on
// strict providers like llama.cpp). Never marshal tool state without this.
func safeToolInput(in json.RawMessage) json.RawMessage {
	if len(in) == 0 || !json.Valid(in) {
		return json.RawMessage("{}")
	}
	return in
}

// previewToolInput is a best-effort variant of safeToolInput for mid-stream use:
// when the accumulated arguments are still an incomplete JSON fragment (the
// common case while deltas are arriving), it closes any dangling string and
// brackets so the payload becomes valid JSON showing everything received so far
// (e.g. a bash script growing line by line). If the fragment cannot be repaired,
// it falls back to "{}". Only safe for previews — always persist the final input
// via safeToolInput once the call is complete.
func previewToolInput(in json.RawMessage) json.RawMessage {
	if len(in) == 0 {
		return json.RawMessage("{}")
	}
	if json.Valid(in) {
		return in
	}
	var stack []byte
	inString := false
	escaped := false
	for _, c := range in {
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			stack = append(stack, '}')
		case '[':
			stack = append(stack, ']')
		case '}', ']':
			if n := len(stack); n > 0 && stack[n-1] == c {
				stack = stack[:n-1]
			}
		}
	}
	repaired := make([]byte, 0, len(in)+len(stack)+2)
	repaired = append(repaired, in...)
	if inString {
		repaired = append(repaired, '"')
	}
	for i := len(stack) - 1; i >= 0; i-- {
		repaired = append(repaired, stack[i])
	}
	if !json.Valid(repaired) {
		return json.RawMessage("{}")
	}
	return json.RawMessage(repaired)
}

// toolDataStateTime extracts the time fields from a tool part for reuse in synthetic states.
func toolDataStateTime(part *session.Part) session.ToolTime {
	if part == nil {
		return session.ToolTime{}
	}
	var td session.ToolPartData
	if json.Unmarshal(part.Data, &td) == nil {
		return td.State.Time
	}
	return session.ToolTime{}
}

// dedupStrings removes duplicate strings from a slice, preserving order.
func dedupStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// mustMarshalJSON marshals v to JSON, panicking on error (for constants/hints only).
func mustMarshalJSON(v any) json.RawMessage {
	data, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("mustMarshalJSON: %v", err))
	}
	return data
}

// extractLastAssistantText returns visible assistant text for L1 continuity (text parts only).
// Reasoning/thinking is UI-only and intentionally excluded from L1.
func extractLastAssistantText(messages []*session.MessageWithParts) string {
	return extractLastAssistantTextOpts(messages, false)
}

// extractLastUserText returns the latest user message text (non-tool, non-system).
// Used to give the LLM explicit continuity on what the user last asked, which is
// otherwise lost when a task is interrupted and a new turn starts without the
// full history being replayed.
func extractLastUserText(messages []*session.MessageWithParts) string {
	for i := len(messages) - 1; i >= 0; i-- {
		msg := messages[i]
		if msg.Info.Role != session.RoleUser {
			continue
		}
		var text string
		for _, p := range msg.Parts {
			if p.Type != session.PartText {
				continue
			}
			var data session.TextPartData
			if json.Unmarshal(p.Data, &data) == nil && data.Text != "" {
				text = data.Text
			}
		}
		if text != "" {
			return text
		}
	}
	return ""
}

// extractLastAssistantTextOpts returns the latest final assistant message text.
// allowReasoning enables reasoning fallback (e.g. search synthesis when models emit answer in thinking).
func extractLastAssistantTextOpts(messages []*session.MessageWithParts, allowReasoning bool) string {
	for i := len(messages) - 1; i >= 0; i-- {
		msg := messages[i]
		if msg.Info.Role != session.RoleAssistant {
			continue
		}
		var text, reasoning string
		hasTool := false
		for _, p := range msg.Parts {
			switch p.Type {
			case session.PartTool:
				hasTool = true
			case session.PartText:
				var data session.TextPartData
				if json.Unmarshal(p.Data, &data) == nil && data.Text != "" {
					text = data.Text
				}
			case session.PartReasoning:
				if allowReasoning {
					var data session.ReasoningPartData
					if json.Unmarshal(p.Data, &data) == nil && data.Text != "" {
						reasoning = data.Text
					}
				}
			}
		}
		if hasTool {
			continue
		}
		if text != "" {
			return text
		}
		if allowReasoning && reasoning != "" {
			return reasoning
		}
	}
	return ""
}

// sourceEntry represents a collected URL with its title, used to build the
// Sources section for search results.
type sourceEntry struct {
	URL   string
	Title string
}

// extractSearchSources scans all messages in a search session and collects
// unique source URLs from browser_search tool calls (extracted from the
// tool output, which lists result URLs).
func extractSearchSources(messages []*session.MessageWithParts) []sourceEntry {
	seen := make(map[string]bool)
	var sources []sourceEntry

	for _, msg := range messages {
		for _, p := range msg.Parts {
			if p.Type != session.PartTool {
				continue
			}
			var data session.ToolPartData
			if json.Unmarshal(p.Data, &data) != nil {
				continue
			}
			if data.Tool != "browser_search" || data.State.Output == nil {
				continue
			}
			for _, u := range extractURLsFromText(*data.State.Output) {
				if !seen[u] {
					seen[u] = true
					sources = append(sources, sourceEntry{URL: u})
				}
			}
		}
	}

	return sources
}

// extractURLsFromText finds all URLs in text that appear after "URL: " markers
// in the browser_search tool output format.
func extractURLsFromText(text string) []string {
	var urls []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		// Match "URL: https://..." pattern from search results
		if after, ok := strings.CutPrefix(line, "URL:"); ok {
			u := strings.TrimSpace(after)
			if strings.HasPrefix(u, "http") {
				urls = append(urls, u)
			}
		}
	}
	return urls
}

// hasSourcesSection checks whether the answer already contains a Sources section
// (so we don't duplicate it if the LLM included one).
func hasSourcesSection(answer string) bool {
	lower := strings.ToLower(answer)
	return strings.Contains(lower, "## sources") ||
		strings.Contains(lower, "**sources**") ||
		strings.Contains(lower, "### sources")
}

// formatSources builds a markdown bullet list of sources with titles when available.
func formatSources(sources []sourceEntry) string {
	var sb strings.Builder
	for i, s := range sources {
		if s.Title != "" {
			fmt.Fprintf(&sb, "%d. [%s](%s)\n", i+1, s.Title, s.URL)
		} else {
			fmt.Fprintf(&sb, "%d. %s\n", i+1, s.URL)
		}
	}
	return sb.String()
}

// shouldBreakResult contains the result of shouldBreak with additional context.
type shouldBreakResult struct {
	shouldBreak bool
	retryNeeded bool // true when hit token limit with only thinking content
	truncated   bool // true when finish=length/max_tokens cut the reply mid-output (partial output exists)
	finish      string
}

// shouldBreak reports whether the last assistant message signals the agent loop should stop.
func shouldBreak(messages []*session.MessageWithParts) shouldBreakResult {
	result := shouldBreakResult{shouldBreak: false, retryNeeded: false, finish: ""}
	if len(messages) == 0 {
		return result
	}
	last := messages[len(messages)-1]
	if last.Info.Role != session.RoleAssistant {
		return result
	}
	if last.Info.Finish != nil {
		f := *last.Info.Finish
		result.finish = f
		// "error" / "aborted" — terminal states
		if f == "error" || f == "aborted" {
			result.shouldBreak = true
			return result
		}
		// "stop" / "end_turn" / "length" / "max_tokens":
		// If the assistant only produced reasoning/thinking and no text or tools,
		// treat it as incomplete and retry. Otherwise the UI can look "stuck"
		// mid-thought (e.g. plan revision that never calls read_plan/ask_user).
		if f == "stop" || f == "end_turn" || f == "length" || f == "max_tokens" {
			if !hasAssistantOutput(last) {
				slog.Warn("assistant finished with no output content (only reasoning) — will retry",
					"finish", f, "parts", len(last.Parts))
				result.retryNeeded = true
				return result
			}
			// "length"/"max_tokens" with partial output: the reply was cut mid-way
			// by the output-token budget. Mark it truncated so the main loop can
			// drop it and re-issue with a larger budget instead of dying silently
			// half-finished. ("stop"/"end_turn" reached this point normally.)
			if f == "length" || f == "max_tokens" {
				result.truncated = true
			}
			result.shouldBreak = true
			return result
		}
	}
	return result
}

// hasAssistantOutput reports whether the assistant message contains meaningful output:
// at least one text part or one tool part. A response with only reasoning/thinking
// content and no actionable output is considered "empty" for task-completion purposes.
func hasAssistantOutput(msg *session.MessageWithParts) bool {
	for _, p := range msg.Parts {
		if p.Type == session.PartText {
			var data session.TextPartData
			if json.Unmarshal(p.Data, &data) == nil && strings.TrimSpace(data.Text) != "" {
				return true
			}
		}
		if p.Type == session.PartTool {
			return true
		}
	}
	return false
}

func lastUserMessageID(messages []*session.MessageWithParts) *session.MessageID {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Info.Role == session.RoleUser {
			id := messages[i].Info.ID
			return &id
		}
	}
	return nil
}

// truncationContinuePrompt 是 loop 内截断自动重试时追加的续写指令：截断回复
// 保留在上下文里，只要求模型从断点接着写，不重写已有内容。
const truncationContinuePrompt = "继续（上一轮回复被输出长度限制截断，请从中断处接着写，不要重复已输出的内容）"

// appendTruncationContinuation 把一个被输出预算截断的 assistant 回复封存为
// finish=stop 并在其后追加续写 user 消息（同一事务），随后广播两条 message
// 更新事件（截断横幅消失、续写指令出现）。
//
// 为什么不再「先删后重发」：删除会让用户已经看到的正文彻底消失，且重发失败
// （DB 争用、请求失败）时连恢复的余地都没有。与路由层「继续」按钮
// （handleRetryPrompt → Store.AppendContinuation）保持同一语义：内容保住、
// 模型从断点续写。
func (lr *LoopRunner) appendTruncationContinuation(ctx context.Context, sessionID session.SessionID, truncated *session.MessageWithParts, agentName string) {
	userMsg := &session.MessageInfo{
		ID:        session.NewMessageID(),
		SessionID: sessionID,
		Role:      session.RoleUser,
		Agent:     agentName,
		ParentID:  &truncated.Info.ID,
		CreatedAt: session.Now(),
		// Internal：这是 loop 自己注入的续写指令，不是用户输入。它延续当前
		// turn（不重置 turn 起点），否则 memory 模式下请求只剩这句指令，
		// 截断前后的工具结果与半截正文都会被切掉。
		Metadata: &session.MessageMetadata{Internal: true},
	}
	if err := lr.storeOf(ctx).AppendContinuation(sessionID, truncated.Info.ID, "stop", userMsg, truncationContinuePrompt); err != nil {
		slog.Error("failed to append continuation for truncated reply", "session", sessionID, "err", err)
		return
	}
	// 同步内存副本并广播：截断横幅消失，续写指令立刻出现在会话里。
	sealed := "stop"
	truncated.Info.Finish = &sealed
	truncated.Info.Error = nil
	lr.Bus.Publish("message.updated", &truncated.Info)
	lr.Bus.Publish("message.updated", userMsg)
}

// findTurnStartIndex returns the index of the first text user message of the
// CURRENT turn, i.e. the first text user message after the last turn-ending
// assistant message. Mid-run injected steering prompts (queue "send now") are
// additional text user messages within the same turn and must not reset the
// turn start — otherwise the model request would drop the original task and
// the tool trace accumulated before the injection.
func findTurnStartIndex(messages []*session.MessageWithParts) int {
	start := 0
	checkedDangling := false
	for i := len(messages) - 1; i >= 0; i-- {
		if isTurnEndAt(messages, i) {
			start = i + 1
			break
		}
		// A tool-call assistant whose results never arrived AND that was
		// abandoned by a later user input (cancelled/lost chain) is never
		// completed by later messages — treat the chain break as a turn
		// boundary so the next user input starts a turn instead of swallowing
		// the abandoned task. A tool-call assistant at the tail with no later
		// user input is merely in-flight and belongs to the current turn.
		// Only the newest tool-call assistant can dangle; older ones are
		// followed by results.
		if !checkedDangling && isAssistantWithToolCalls(messages[i]) {
			checkedDangling = true
			if danglingToolChainEnd(messages, i) {
				start = i + 1
				break
			}
		}
	}
	for i := start; i < len(messages); i++ {
		if isTurnStartUserMessage(messages[i]) {
			return i
		}
	}
	return -1
}

// findCompletedTurnStartIndex returns the index of the first text user message
// of the most recent COMPLETED turn — the turn that ended at the last
// turn-ending assistant message. Used at loop exit where the turn is finished.
func findCompletedTurnStartIndex(messages []*session.MessageWithParts) int {
	// Find the last turn-ending assistant message; the turn that ended there
	// began right after the previous turn-ending assistant message.
	end := len(messages)
	for i := len(messages) - 1; i >= 0; i-- {
		if isTurnEndAt(messages, i) {
			end = i
			break
		}
	}
	start := 0
	for j := end - 1; j >= 0; j-- {
		if isTurnEndAt(messages, j) {
			start = j + 1
			break
		}
	}
	for i := start; i < end; i++ {
		if isTurnStartUserMessage(messages[i]) {
			return i
		}
	}
	return -1
}

// isAssistantWithToolCalls reports whether the message is an assistant message
// carrying tool calls (stored as tool parts on the assistant message).
func isAssistantWithToolCalls(m *session.MessageWithParts) bool {
	if m.Info.Role != session.RoleAssistant {
		return false
	}
	for _, p := range m.Parts {
		if p.Type == session.PartTool {
			return true
		}
	}
	return false
}

// hasToolResultAfter reports whether the tool results of the assistant message
// at index i arrive (a user message carrying tool parts) before the next
// assistant message. When they don't, the tool chain is dangling.
func hasToolResultAfter(messages []*session.MessageWithParts, i int) bool {
	for j := i + 1; j < len(messages); j++ {
		if messages[j].Info.Role == session.RoleAssistant {
			return false
		}
		if messages[j].Info.Role == session.RoleUser {
			for _, p := range messages[j].Parts {
				if p.Type == session.PartTool {
					return true
				}
			}
		}
	}
	return false
}

// danglingToolChainEnd reports whether the tool-call assistant at index i heads
// an abandoned chain: its tool results never arrived and a later real user
// input started something new. An assistant still waiting for its results at
// the tail of the message list is in-flight, not dangling.
func danglingToolChainEnd(messages []*session.MessageWithParts, i int) bool {
	if hasToolResultAfter(messages, i) {
		return false
	}
	for j := i + 1; j < len(messages); j++ {
		if isTurnStartUserMessage(messages[j]) {
			return true
		}
	}
	return false
}

// isTextUserMessage reports whether the message is a user message carrying a
// non-empty text part (tool-result user messages do not qualify).
func isTextUserMessage(m *session.MessageWithParts) bool {
	return m.Info.Role == session.RoleUser && hasTextPart(m)
}

// isTurnEndAssistantMessage reports whether an assistant message ended the turn.
// A terminal finish with no tool calls ends the turn ("stop"/"end_turn"/"length"/
// "max_tokens"); "error"/"aborted" end it regardless. An assistant message with
// tool calls never ends the turn — tool results continue it — even when the
// provider reported finish "stop" alongside the calls.
func isTurnEndAssistantMessage(m *session.MessageWithParts) bool {
	if m.Info.Role != session.RoleAssistant || m.Info.Finish == nil {
		return false
	}
	f := *m.Info.Finish
	if f == "error" || f == "aborted" {
		return true
	}
	for _, p := range m.Parts {
		if p.Type == session.PartTool {
			return false
		}
	}
	return true
}

func toProviderMessages(messages []*session.MessageWithParts, memoryMode bool, all []*session.MessageWithParts, sliceStart int, opts messageConvertOpts) []provider.ModelMessage {
	// Memory mode: filter to the current turn only. Context is sent via SessionSummary (L1)
	// so user message text stays stable within a turn for KV cache. sliceStart carries
	// the turn start (first text user message of the turn) so mid-run injected
	// steering prompts stay inside the slice instead of truncating the turn.
	if memoryMode {
		start := sliceStart
		if start < 0 || start >= len(messages) {
			// Fallback: last real user input (text or attached files).
			start = -1
			for i := len(messages) - 1; i >= 0; i-- {
				if isTurnStartUserMessage(messages[i]) {
					start = i
					break
				}
			}
		}

		if start >= 0 {
			// Include everything from the turn-start user message onwards
			// plus any preceding tool-result messages (for ongoing tool chains)
			filtered := messages[start:]
			return convertMessages(filtered, opts)
		}
	}

	// No memory: send the full conversation history and let the model's context
	// window be the limit. Memory mode is the right solution for long sessions.
	return convertMessages(messages, opts)
}

func (lr *LoopRunner) persistToolResultCompression(ctx context.Context, sessionID session.SessionID, messages []*session.MessageWithParts, cfg ToolCompressionConfig) {
	updated := ApplyToolResultCompression(messages, cfg)
	for _, part := range updated {
		if err := lr.storeOf(ctx).UpdatePart(part); err != nil {
			slog.Warn("persist tool result compression", "session", sessionID, "part", part.ID, "err", err)
			continue
		}
		lr.Bus.Publish("message.part.updated", session.PartUpdatedEvent{
			MessageID: string(part.MessageID),
			SessionID: string(sessionID),
			PartID:    string(part.ID),
			FullPart:  part,
		})
	}
	if len(updated) > 0 {
		slog.Debug("persisted tool result compression", "session", sessionID, "parts", len(updated))
	}
}

func convertMessages(messages []*session.MessageWithParts, opts messageConvertOpts) []provider.ModelMessage {
	var result []provider.ModelMessage
	dateInjected := false

	for _, m := range messages {
		// Collect text, tool, and file parts
		var textParts []string
		var reasoningParts []string
		var toolCallParts []session.ToolPartData
		var toolResultParts []session.ToolPartData
		var imageParts []provider.MessageImage
		var nonImageFiles []string

		for _, p := range m.Parts {
			switch p.Type {
			case session.PartText:
				var data session.TextPartData
				json.Unmarshal(p.Data, &data)
				if data.Text != "" {
					textParts = append(textParts, data.Text)
				}
			case session.PartReasoning:
				var data session.ReasoningPartData
				json.Unmarshal(p.Data, &data)
				if data.Text != "" {
					reasoningParts = append(reasoningParts, data.Text)
				}
			case session.PartTool:
				var data session.ToolPartData
				json.Unmarshal(p.Data, &data)
				if m.Info.Role == session.RoleAssistant {
					toolCallParts = append(toolCallParts, data)
				} else {
					toolResultParts = append(toolResultParts, data)
				}
			case session.PartFile:
				var data session.FilePartData
				json.Unmarshal(p.Data, &data)
				if data.IsImage() {
					imageParts = append(imageParts, provider.MessageImage{
						MediaType: data.MediaType,
						Data:      data.Data,
					})
				} else if data.FileName != "" {
					nonImageFiles = append(nonImageFiles, data.FileName)
				}
			}
		}

		if m.Info.Role == session.RoleAssistant && len(toolCallParts) > 0 {
			// Assistant message with tool calls: emit as a single message with tool_calls array
			var calls []oaiToolCall
			for _, tc := range toolCallParts {
				// Skip tool calls with empty name — some providers emit a
				// start event before the function name arrives, leaving a
				// nameless entry in the DB. Sending it causes 400 errors.
				if strings.TrimSpace(tc.Tool) == "" {
					continue
				}
				call := oaiToolCall{
					ID:   tc.CallID,
					Type: "function",
				}
				call.Function.Name = tc.Tool
				// Arguments must be a JSON string (the OpenAI API expects a string,
				// not a raw object); legacy corrupted inputs degrade to "{}".
				call.Function.Arguments = string(safeToolInput(tc.State.Input))
				calls = append(calls, call)
			}
			if len(calls) == 0 {
				// All tool calls had empty names — treat as a plain assistant message.
				// Skip it entirely when there is no text either: an empty assistant
				// message carries no information, and strict providers reject
				// message lists ending in consecutive assistant messages (llama.cpp:
				// "Cannot have 2 or more assistant messages at the end of the list").
				content := strings.Join(textParts, "")
				if content == "" {
					continue
				}
				// 历史回传不做任何转义改写：内容字节保真（KV cache 前缀稳定），
				// 上游误解析/损坏由 executeTool 入口防御与重试链路兜底。
				msg := provider.ModelMessage{Role: "assistant"}
				msg.Content, _ = json.Marshal(content)
				if len(reasoningParts) > 0 {
					msg.Reasoning = compressReasoningForReplay(strings.Join(reasoningParts, ""))
				}
				result = append(result, msg)
				continue
			}
			toolCallsJSON, _ := json.Marshal(calls)

			msg := provider.ModelMessage{
				Role:      "assistant",
				ToolCalls: toolCallsJSON,
			}
			if len(textParts) > 0 {
				content := strings.Join(textParts, "")
				msg.Content, _ = json.Marshal(content)
			}
			if len(reasoningParts) > 0 {
				msg.Reasoning = compressReasoningForReplay(strings.Join(reasoningParts, ""))
			}
			result = append(result, msg)
		} else if m.Info.Role == session.RoleUser && len(toolResultParts) > 0 {
			// User message with tool results: emit each as a separate role=tool message
			for _, tr := range toolResultParts {
				// Safety: skip tool results with empty CallID — these would be
				// sent as role=tool without tool_call_id, causing 400 errors.
				if strings.TrimSpace(tr.CallID) == "" {
					slog.Warn("skipping tool result with empty CallID",
						"tool", tr.Tool, "messageID", m.Info.ID)
					continue
				}
				output := ""
				if tr.State.Output != nil {
					output = tool.LimitToolOutputForTool(tr.Tool, *tr.State.Output)
				} else if tr.State.Error != nil {
					output = "Error: " + *tr.State.Error
				}
				// 工具结果原文回传、不做转义改写：落库与回传字节一致（KV cache
				// 前缀稳定），上游误解析/损坏由 executeTool 入口防御兜底。
				content, _ := json.Marshal(output)
				msg := provider.ModelMessage{
					Role:       "tool",
					Content:    content,
					ToolCallID: tr.CallID,
					Name:       tr.Tool,
				}
				if tr.State.Image != nil {
					msg.Images = []provider.MessageImage{{
						MediaType: tr.State.Image.MediaType,
						Data:      tr.State.Image.Data,
					}}
				}
				result = append(result, msg)
			}
		} else {
			// Plain text message (possibly with image/file attachments)
			content := strings.Join(textParts, "")

			if opts.injectDate && !dateInjected && m.Info.Role == session.RoleUser {
				// Freeze to the message's CreatedAt so re-converts (and midnight
				// crossings) never rewrite history prefixes for KV cache.
				currentDate := sessionDateForMessage(m.Info.CreatedAt)
				content = fmt.Sprintf("[Current date: %s]\n\n%s", currentDate, content)
				dateInjected = true
			}

			// Append non-image file references to the text content
			if len(nonImageFiles) > 0 {
				if content != "" {
					content += "\n\n"
				}
				content += "用户上传了以下文件（模型无法直接查看其内容，需使用工具读取）：\n"
				for _, fname := range nonImageFiles {
					content += "- " + fname + "\n"
				}
			}

			if len(imageParts) > 0 {
				// User message with image attachments: emit as content array with images
				msg := provider.ModelMessage{
					Role:   string(m.Info.Role),
					Images: imageParts,
				}
				if content != "" {
					contentJSON, _ := json.Marshal(content)
					msg.Content = contentJSON
				}
				result = append(result, msg)
			} else if content != "" {
				contentJSON, _ := json.Marshal(content)
				msg := provider.ModelMessage{
					Role:    string(m.Info.Role),
					Content: contentJSON,
				}
				if m.Info.Role == session.RoleAssistant && len(reasoningParts) > 0 {
					msg.Reasoning = compressReasoningForReplay(strings.Join(reasoningParts, ""))
				}
				result = append(result, msg)
			}
		}
	}
	// Do not ephemerally rewrite tool results here — history must stay byte-stable
	// for KV cache. Compression is persisted at turn end / compaction instead.
	return mergeConsecutiveAssistantMessages(sanitizeToolPairing(result))
}

// oaiToolCall is the OpenAI chat-format tool call entry used in assistant
// tool_calls arrays.
type oaiToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// missingToolResultText fills in for tool results that never arrived (cancelled
// or lost tool chains). DeepSeek and other strict endpoints 400 with
// "An assistant message with 'tool_calls' must be followed by tool messages
// responding to each 'tool_call_id'", so the call must be answered with a
// placeholder instead of being left dangling.
const missingToolResultText = "Error: tool result missing (the call was interrupted before completing). Ignore this tool call and continue."

// sanitizeToolPairing enforces OpenAI/DeepSeek tool-call pairing invariants on
// the converted message list:
//
//  1. every tool_call_id declared on an assistant message must be answered by a
//     role=tool message — interrupted chains get a placeholder result inserted
//     right after that assistant's result block;
//  2. role=tool messages whose tool_call_id was never declared (empty CallID
//     results, calls dropped for empty names) are dropped.
//
// The transform is deterministic and no-ops on well-paired history, so the
// KV cache prefix of a healthy conversation never changes.
func sanitizeToolPairing(msgs []provider.ModelMessage) []provider.ModelMessage {
	declared := make(map[string]bool)
	for _, m := range msgs {
		if m.Role != "assistant" || len(m.ToolCalls) == 0 {
			continue
		}
		var calls []oaiToolCall
		if err := json.Unmarshal(m.ToolCalls, &calls); err != nil {
			continue
		}
		for _, c := range calls {
			if strings.TrimSpace(c.ID) != "" {
				declared[c.ID] = true
			}
		}
	}
	if len(declared) == 0 {
		// No tool calls anywhere: keep the list as-is unless orphan tool
		// messages (results without declarations) need dropping.
		hasTool := false
		for _, m := range msgs {
			if m.Role == "tool" {
				hasTool = true
				break
			}
		}
		if !hasTool {
			return msgs
		}
	}

	out := make([]provider.ModelMessage, 0, len(msgs))
	// pending tracks the declared-but-unanswered ids of the most recent tool_calls
	// message; tool results must answer the open block they belong to.
	var pending []string
	answerPending := func(id string) bool {
		for i, p := range pending {
			if p == id {
				pending = append(pending[:i], pending[i+1:]...)
				return true
			}
		}
		return false
	}
	flush := func() {
		if len(pending) == 0 {
			return
		}
		out = append(out, placeholderToolMessages(pending)...)
		pending = nil
	}

	for _, m := range msgs {
		switch {
		case m.Role == "assistant" && len(m.ToolCalls) > 0:
			flush()
			var calls []oaiToolCall
			if err := json.Unmarshal(m.ToolCalls, &calls); err == nil {
				for _, c := range calls {
					if strings.TrimSpace(c.ID) != "" {
						pending = append(pending, c.ID)
					}
				}
			}
			out = append(out, m)
		case m.Role == "tool":
			id := strings.TrimSpace(m.ToolCallID)
			if !declared[id] || !answerPending(id) {
				// Orphan result (id never declared on an assistant) or duplicate
				// answer for an already-answered call — strict endpoints 400 on both.
				continue
			}
			out = append(out, m)
		default:
			// A non-tool message closes the current result block; unanswered
			// calls in it can no longer be answered naturally.
			flush()
			out = append(out, m)
		}
	}
	flush()
	return out
}

// placeholderToolMessages emits one placeholder role=tool message per missing
// tool_call_id, in declaration order.
func placeholderToolMessages(ids []string) []provider.ModelMessage {
	content, _ := json.Marshal(missingToolResultText)
	out := make([]provider.ModelMessage, 0, len(ids))
	for _, id := range ids {
		out = append(out, provider.ModelMessage{
			Role:       "tool",
			Content:    content,
			ToolCallID: id,
		})
	}
	return out
}

// mergeConsecutiveAssistantMessages folds adjacent plain assistant messages into
// one. Sessions whose tool parts lost their Tool/CallID to legacy DB corruption
// degrade their tool_calls/tool results into plain assistant messages, and
// strict providers (llama.cpp) reject a list ending in 2+ assistant messages
// with "Cannot have 2 or more assistant messages at the end of the list." The
// merge is deterministic, so the KV cache prefix stays stable per history.
func mergeConsecutiveAssistantMessages(msgs []provider.ModelMessage) []provider.ModelMessage {
	if len(msgs) < 2 {
		return msgs
	}
	merged := make([]provider.ModelMessage, 0, len(msgs))
	for _, msg := range msgs {
		if msg.Role == "assistant" && len(merged) > 0 {
			prev := &merged[len(merged)-1]
			// Only fold plain text-only messages; anything carrying tool_calls must
			// stay a distinct message to keep its pairing with role=tool results.
			if prev.Role == "assistant" && len(prev.ToolCalls) == 0 && len(msg.ToolCalls) == 0 {
				var a, b string
				_ = json.Unmarshal(prev.Content, &a)
				_ = json.Unmarshal(msg.Content, &b)
				// 思考内容随消息合并一并拼接（MiMo/DeepSeek 系回传依赖）。
				if msg.Reasoning != "" {
					if prev.Reasoning != "" {
						prev.Reasoning += "\n"
					}
					prev.Reasoning += msg.Reasoning
				}
				if a == "" && b == "" {
					continue
				}
				prev.Content, _ = json.Marshal(a + b)
				continue
			}
		}
		merged = append(merged, msg)
	}
	return merged
}

func mcpToolLookup(tools map[string]mcp.ToolDef, shortName string) (qualified string, ok bool) {
	if _, ok := tools[shortName]; ok {
		return shortName, true
	}
	suffix := "__" + shortName
	for name := range tools {
		if strings.HasSuffix(name, suffix) {
			return name, true
		}
	}
	return "", false
}

func buildSystemPrompt(a Agent, workDir, stateDir string, memoryEnabled bool, agentMDContent string, hasMemoryMD bool, mcpServers []mcp.ServerInfo, skillList []skills.Skill, viewportWidth int, viewportHeight int) string {
	if stateDir == "" {
		stateDir = workDir
	}
	// ✅ P0修复: 移除动态时间戳,确保system prompt稳定性以支持KV Cache
	// 日期信息将通过user message注入(见convertMessages)
	systemBody := substituteProjectIndexWhenAgentMD(a.System, a.ID, agentMDContent != "")
	systemBody = stripRedundantExplorationPrompts(systemBody, a.ID, agentMDContent != "")
	prompt := fmt.Sprintf(`%s

Working directory: %s
Platform: %s/%s`, systemBody, workDir, runtime.GOOS, runtime.GOARCH)

	// 放在 system prompt 开尾部，确保模型在生成 thinking/reasoning 时优先注意到语言要求
	prompt += "\n\n" + ResponseLanguagePrompt()

	prompt += fmt.Sprintf("\n\n## 状态路径\n%s（notes/archives/plan）\n", paths.StateRoot(stateDir))

	// Disclose the depth-1 layout of the working directory: in multi-repo
	// workspaces (e.g. repo checkouts below the workspace root) relative tool
	// paths must carry the subdirectory prefix, which models routinely miss.
	if hint := orient.SubdirLine(workDir); hint != "" {
		prompt += "\n### 工作目录结构\n" + hint + "\n"
	}

	if agentMDContent != "" {
		prompt += filterAgentMDForRole(agentMDContent, a.ID)
	}

	// MEMORY.md body is injected via L1's per-turn memory block (dynamicL0),
	// not here — keeping BaseSystem stable preserves the system-prefix KV
	// cache when memory grows.

	canWriteFiles := a.HasTool("write") || a.HasTool("edit")
	prompt += "\n\n" + memoryMDPrompt(canWriteFiles, hasMemoryMD)

	// When no MEMORY.md exists and the agent can create one, prompt it to do so.
	if !hasMemoryMD && canWriteFiles {
		prompt += "\n\n本项目中未找到 MEMORY.md 文件。如果项目有任何值得记录的知识，你应该使用 write 工具在 .minicode/MEMORY.md 创建一个。"
	}

	// MCP：只注入服务器清单 + 服务器 instructions（工具 schema 不注入，由 mcp
	// 网关工具按需连接后查询，避免闲置服务器长期占用工具位与上下文）。
	if len(mcpServers) > 0 {
		prompt += "\n\n" + mcpServersPrompt(mcpServers)
	}

	// Skills：仅列名称/描述/入口路径，提示按需读取，不展开技能正文。
	if len(skillList) > 0 {
		prompt += "\n\n## Skills\n" + skillsPromptBody(skillList)
	}

	if memoryEnabled {
		prompt += "\n\n历史上下文在 L1 Agentic Memory。重复问题先查 L1 或 memory_recall，勿编造。"
	}

	if agentMDContent == "" {
		if wf := roleWorkflowFallback(a.ID); wf != "" {
			prompt += "\n\n" + wf
		}
	}

	// Exploration budget: skip when AGENT.md is present (it contains the budget section).
	// Only inject as fallback when AGENT.md is absent.
	if agentMDContent == "" {
		prompt += "\n\n" + explorationBudgetPrompt()
		prompt += "\n\n" + projectNotesPrompt(canWriteFiles)
	}

	if a.ID == "note" {
		prompt += "\n\n" + markdownCapabilitiesPrompt()
		prompt += viewportPrompt(viewportWidth, viewportHeight)
	}

	return prompt
}

// MCP instructions 与会话提示的注入上限（每台服务器 / 全部服务器）。
const (
	mcpInstructionsPerServerChars = 2000
	mcpInstructionsTotalChars     = 6000
)

// mcpServersPrompt 渲染「## MCP 服务器」区块：服务器清单（工具数）+ 服务器
// instructions。真实工具名/参数 schema 不在这里列出，由 mcp 元工具按需查询。
func mcpServersPrompt(servers []mcp.ServerInfo) string {
	var b strings.Builder
	b.WriteString("## MCP 服务器\n")
	b.WriteString("MCP 服务器的工具没有直接注入到工具列表：需要用到某台服务器时，先调用 mcp 工具（action=list_tools, serverID=<服务器>）连接并查看工具，再用 action=call 调用；用完可 action=close 断开（空闲 5 分钟也会自动断开，无需常驻）。\n")
	total := 0
	sorted := append([]mcp.ServerInfo(nil), servers...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	for _, s := range sorted {
		fmt.Fprintf(&b, "\n### %s（%d 个工具）\n", s.ID, s.ToolCount())
		if s.Instructions == "" {
			continue
		}
		budget := mcpInstructionsPerServerChars
		if remain := mcpInstructionsTotalChars - total; remain < budget {
			budget = remain
		}
		if budget <= 0 {
			b.WriteString("（更多 instructions 已省略）\n")
			continue
		}
		instructions := s.Instructions
		if len(instructions) > budget {
			instructions = truncateText(instructions, budget)
		}
		total += len(instructions)
		b.WriteString(instructions)
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// skillLineBudget 限制每条 skill 提示行的 token 上限（需求：≤100 token）。
const skillLineBudget = 100

// skillsPromptBody 生成技能清单：每条一行「名称: 描述 → 入口路径」，行预算
// 内截断描述；仅告知存在与路径，不展开技能正文。
func skillsPromptBody(list []skills.Skill) string {
	var b strings.Builder
	b.WriteString("仅在任务与某条 skill 相关时才使用：用 read 工具读其入口文件加载，平时忽略。skill 文件可直接用 write/edit 修改。\n")
	for _, sk := range list {
		b.WriteString(formatSkillLine(sk))
		b.WriteString("\n")
	}
	return b.String()
}

// formatSkillLine 生成单条 skill 提示行，保证整行 estimateTextTokens ≤ skillLineBudget。
func formatSkillLine(sk skills.Skill) string {
	desc := strings.TrimSpace(sk.Description)
	if idx := strings.IndexAny(desc, "\n\r"); idx >= 0 {
		desc = desc[:idx] // 只取描述首行
	}
	desc = strings.ReplaceAll(desc, "\t", " ")
	entry := sk.EntryPath()

	// 固定开销："- " + 名称 + ": " + " → " + 入口 + 1（estimateTextTokens 恒 +1）。
	overhead := 2 + estimateTextTokens(sk.Name) + 2 + 2 + estimateTextTokens(entry) + 1
	budget := skillLineBudget - overhead
	if budget < 8 {
		budget = 8
	}
	desc = truncateTokens(desc, budget)
	if desc == "" {
		desc = "skill"
	}
	return fmt.Sprintf("- %s: %s → %s", sk.Name, desc, entry)
}

// truncateTokens 按 token 估算截断文本到 budget 以内（按 rune 截，UTF-8 安全）。
func truncateTokens(s string, budget int) string {
	if estimateTextTokens(s) <= budget {
		return s
	}
	runes := []rune(s)
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if estimateTextTokens(string(runes[:mid])) <= budget {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	out := strings.TrimSpace(string(runes[:lo]))
	if out != "" {
		out += "…"
	}
	return out
}

func mustMarshal(v any) json.RawMessage {
	if v == nil {
		return nil
	}
	data, _ := json.Marshal(v)
	return data
}

// httpStatusRe matches independent HTTP 5xx status codes (e.g. "500", "502") without
// false-positiving on arbitrary numbers containing "500" (e.g. token counts like "130500").
var httpStatusRe = regexp.MustCompile(`\b(5\d{2})\b`)

// isTransientError returns true for errors that are worth retrying
// (rate limits, timeouts, connection resets, server errors).
func isTransientError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	lower := strings.ToLower(msg)

	// Non-retryable errors: check first to avoid false positives from numeric substring matches.
	for _, s := range []string{
		"context length", "context_length_exceeded", "maximum context",
		"too many tokens", "invalid_api_key", "invalid api key",
		"permission", "model_not_found", "does not exist",
	} {
		if strings.Contains(lower, s) {
			return false
		}
	}

	// Rate limiting
	if strings.Contains(lower, "rate limit") || strings.Contains(lower, "429") {
		return true
	}
	// Server errors — match independent HTTP status codes, not arbitrary substrings.
	if regexp.MustCompile(`\b(5\d{2})\b`).MatchString(lower) {
		return true
	}
	// Connection-level issues
	if strings.Contains(lower, "connection reset") || strings.Contains(lower, "eof") ||
		strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded") ||
		strings.Contains(lower, "refused") || strings.Contains(lower, "temporary") {
		return true
	}
	// HTTP/2 stream errors from the provider (e.g. "stream ID 37; INTERNAL_ERROR; received from peer").
	// These are transient transport-level failures (peer aborted mid-stream) and are safe to retry.
	if strings.Contains(lower, "stream read error") || strings.Contains(lower, "stream error") ||
		strings.Contains(lower, "internal_error") || strings.Contains(lower, "received from peer") ||
		strings.Contains(lower, "stream id ") {
		return true
	}
	// overloaded (通用 HTTP 529 / API 过载)
	if strings.Contains(lower, "overloaded") {
		return true
	}
	return false
}

// ensureStartsWithUser trims leading messages until the slice starts with a "user"
// role message, which is required for valid LLM conversation structure.
func ensureStartsWithUser(messages []provider.ModelMessage) []provider.ModelMessage {
	_, remaining := splitLeadingNonUser(messages)
	return remaining
}

// splitLeadingNonUser strips leading non-user messages off the front of
// messages and returns (stripped, remaining) — the same trim ensureStartsWithUser
// performs, but also handing back what was removed. A caller that is about to
// discard this prefix outright (a "truncate" strategy) can ignore it exactly
// like ensureStartsWithUser; a caller that already committed to keeping the
// removed content by summarizing an "old" slice (compactMessages' LLM-summary
// path) must fold `stripped` back into that slice instead, or the content
// vanishes from both the summary and the sent request with no trace.
func splitLeadingNonUser(messages []provider.ModelMessage) (stripped, remaining []provider.ModelMessage) {
	i := 0
	for i < len(messages) && messages[i].Role != "user" {
		i++
	}
	return messages[:i], messages[i:]
}

// isContextLengthError returns true when the provider rejects the request because
// the prompt exceeds the model's maximum context window.
//
// Deprecated: context compaction is now purely proactive (based on token estimates
// vs context window), no longer triggered by provider error strings.
func isContextLengthError(_ error) bool {
	return false
}

// RunSearchSession creates an ephemeral search-agent session, runs the full loop,
// and returns the synthesised assistant text. The session is deleted on completion.
func (lr *LoopRunner) RunSearchSession(ctx context.Context, query, dir, model string) (string, error) {
	if dir == "" {
		dir = lr.Dir
	}
	ctx = lr.bindScope(ctx, dir)
	if model == "" {
		dp := lr.Registry.Default()
		if dp == nil {
			dp = lr.DefaultProvider
		}
		if dp != nil {
			models := dp.Models()
			if len(models) > 0 {
				model = models[0].ID
			}
		}
	}

	sess := &session.Session{
		ID:          session.NewSessionID(),
		ProjectID:   dir,
		Directory:   dir,
		Title:       "Search: " + truncateText(query, 60),
		Model:       model,
		SessionType: "search",
		CreatedAt:   session.Now(),
		UpdatedAt:   session.Now(),
	}
	if err := lr.storeOf(ctx).Create(sess); err != nil {
		return "", fmt.Errorf("create search session: %w", err)
	}

	// Always clean up the ephemeral session when done.
	defer func() {
		if err := lr.storeOf(ctx).Delete(sess.ID); err != nil {
			slog.Warn("delete ephemeral search session", "session", sess.ID, "err", err)
		}
	}()

	// Create the initial user message.
	userMsg := &session.MessageInfo{
		ID:        session.NewMessageID(),
		SessionID: sess.ID,
		Role:      session.RoleUser,
		Agent:     "search",
		CreatedAt: session.Now(),
	}
	if err := lr.storeOf(ctx).CreateMessage(userMsg); err != nil {
		return "", fmt.Errorf("create search user message: %w", err)
	}
	textData, _ := json.Marshal(session.TextPartData{Text: query})
	userPart := &session.Part{
		ID:        session.NewPartID(),
		MessageID: userMsg.ID,
		SessionID: sess.ID,
		Type:      session.PartText,
		Data:      textData,
		CreatedAt: session.Now(),
		UpdatedAt: session.Now(),
	}
	if err := lr.storeOf(ctx).CreatePart(userPart); err != nil {
		return "", fmt.Errorf("create search user part: %w", err)
	}

	// Run a capped child loop — search sessions need at most a few turns
	// (browser_search → synthesise). Without a cap, a misbehaving LLM could spin
	// for 1000 steps. The search agent prompt uses one browser_search call per
	// session, so 8 steps gives ample room.
	childRunner := *lr
	childRunner.MaxSteps = 8
	childRunner.DebugMu = &sync.Mutex{}
	if err := childRunner.RunLoop(ctx, sess.ID, "search", 0, 0, ""); err != nil {
		return "", fmt.Errorf("search loop: %w", err)
	}

	// Extract the final synthesised assistant text.
	msgs, err := lr.storeOf(ctx).GetMessages(sess.ID, "", 1000)
	if err != nil {
		return "", fmt.Errorf("load search messages: %w", err)
	}
	answer := extractLastAssistantTextOpts(msgs, true)
	if strings.TrimSpace(answer) == "" {
		return "The search agent did not produce a final answer (it may have run out of steps or every page fetch failed). Try a narrower query.", nil
	}

	// Collect source URLs from all browser_search tool calls in the session.
	// This guarantees a Sources section even if the LLM forgets to include
	// one in its final text.
	sources := extractSearchSources(msgs)
	if len(sources) > 0 && !hasSourcesSection(answer) {
		answer += "\n\n## Sources\n\n" + formatSources(sources)
	}

	return answer, nil
}

func truncateText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	// Clamp to a valid UTF-8 rune boundary to avoid cutting multi-byte characters.
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max] + "…"
}

// downgradeReasoningMode steps down reasoning effort on thinking-overflow retries
// without mutating BaseSystem or message history (KV-cache friendly).
func downgradeReasoningMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "high":
		return "medium"
	case "medium":
		return "low"
	case "low":
		return "none"
	default:
		return "none"
	}
}

// modelRequestParams loads per-model request overrides from global preferences.
func (lr *LoopRunner) modelRequestParams(modelID string) map[string]any {
	if lr == nil || lr.GlobalDB == nil || modelID == "" {
		return nil
	}
	pref, ok, err := session.GetModelPreference(lr.GlobalDB, modelID)
	if err != nil || !ok || len(pref.RequestParams) == 0 {
		return nil
	}
	// Shallow copy so provider merge cannot mutate the cached preference map.
	out := make(map[string]any, len(pref.RequestParams))
	for k, v := range pref.RequestParams {
		out[k] = v
	}
	return out
}
