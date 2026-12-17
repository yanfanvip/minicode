package server

import (
	"net/http"
	"sort"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

// CacheStats 缓存统计数据
type CacheStats struct {
	SessionID    string  `json:"sessionId"`
	Model        string  `json:"model"`
	Timestamp    int64   `json:"timestamp"`
	InputTokens  int     `json:"inputTokens"`
	OutputTokens int     `json:"outputTokens"`
	CacheRead    int     `json:"cacheRead"`
	CacheWrite   int     `json:"cacheWrite"`
	CacheHitRate float64 `json:"cacheHitRate"` // 缓存命中率 = cacheRead / inputTokens
	TotalCost    float64 `json:"totalCost"`
	Duration     int64   `json:"duration"` // 请求耗时(毫秒)
}

// SessionCacheSummary 会话缓存汇总
type SessionCacheSummary struct {
	SessionID            string  `json:"sessionId"`
	Title                string  `json:"title"`
	Model                string  `json:"model"`
	TotalRequests        int     `json:"totalRequests"`
	TotalInputTokens     int     `json:"totalInputTokens"`
	TotalOutputTokens    int     `json:"totalOutputTokens"`
	TotalReasoningTokens int     `json:"totalReasoningTokens"`
	TotalCacheRead       int     `json:"totalCacheRead"`
	TotalCacheWrite      int     `json:"totalCacheWrite"`
	AvgCacheHitRate      float64 `json:"avgCacheHitRate"`
	TotalCost            float64 `json:"totalCost"`
	TotalDuration        int64   `json:"totalDuration"`
	FirstRequestAt       int64   `json:"firstRequestAt"`
	LastRequestAt        int64   `json:"lastRequestAt"`
}

// SessionUsage 单个会话的消耗统计
type SessionUsage struct {
	SessionID            string  `json:"sessionId"`
	Title                string  `json:"title"`
	Model                string  `json:"model"`
	SessionType          string  `json:"sessionType"` // "coding", "plan", etc.
	TotalRequests        int     `json:"totalRequests"`
	TotalInputTokens     int     `json:"totalInputTokens"`
	TotalOutputTokens    int     `json:"totalOutputTokens"`
	TotalReasoningTokens int     `json:"totalReasoningTokens"`
	TotalCacheRead       int     `json:"totalCacheRead"`
	TotalCacheWrite      int     `json:"totalCacheWrite"`
	AvgCacheHitRate      float64 `json:"avgCacheHitRate"`
	TotalCost            float64 `json:"totalCost"`
	FirstRequestAt       int64   `json:"firstRequestAt"`
	LastRequestAt        int64   `json:"lastRequestAt"`
}

// OverallCacheStats 整体统计
type OverallCacheStats struct {
	TotalSessions        int                      `json:"totalSessions"`
	TotalRequests        int                      `json:"totalRequests"`
	TotalInputTokens     int                      `json:"totalInputTokens"`
	TotalOutputTokens    int                      `json:"totalOutputTokens"`
	TotalReasoningTokens int                      `json:"totalReasoningTokens"`
	TotalCacheRead       int                      `json:"totalCacheRead"`
	TotalCacheWrite      int                      `json:"totalCacheWrite"`
	AvgCacheHitRate      float64                  `json:"avgCacheHitRate"`
	TotalCost            float64                  `json:"totalCost"`
	TimeRange            string                   `json:"timeRange"` // "today", "week", "month", "all"
	TopModels            []ModelUsage             `json:"topModels"`
	Sessions             []SessionUsage           `json:"sessions"`
	TotalCompactions     int                      `json:"totalCompactions"`
	CompactionSessions   []SessionCompactionUsage `json:"compactionSessions"`
	// AllTime 为全时段累计汇总，不随 range 过滤，供页面「总统计」卡片使用。
	AllTime AllTimeCacheTotals `json:"allTime"`
}

// AllTimeCacheTotals 全时段累计统计（与时间范围筛选无关）
type AllTimeCacheTotals struct {
	TotalSessions        int     `json:"totalSessions"`
	TotalRequests        int     `json:"totalRequests"`
	TotalInputTokens     int     `json:"totalInputTokens"`
	TotalOutputTokens    int     `json:"totalOutputTokens"`
	TotalReasoningTokens int     `json:"totalReasoningTokens"`
	TotalCacheRead       int     `json:"totalCacheRead"`
	TotalCacheWrite      int     `json:"totalCacheWrite"`
	AvgCacheHitRate      float64 `json:"avgCacheHitRate"`
	TotalCost            float64 `json:"totalCost"`
	TotalCompactions     int     `json:"totalCompactions"`
	CompactionSessions   int     `json:"compactionSessions"`
}

type ModelUsage struct {
	Model                string  `json:"model"`
	RequestCount         int     `json:"requestCount"`
	TotalInputTokens     int     `json:"totalInputTokens"`
	TotalOutputTokens    int     `json:"totalOutputTokens"`
	TotalReasoningTokens int     `json:"totalReasoningTokens"`
	TotalCacheRead       int     `json:"totalCacheRead"`
	TotalCacheWrite      int     `json:"totalCacheWrite"`
	CacheHitRate         float64 `json:"cacheHitRate"`
	TotalCost            float64 `json:"totalCost"`
	ContextWindowTokens  int     `json:"contextWindowTokens,omitempty"`
	ContextWindowSource  string  `json:"contextWindowSource,omitempty"`
}

// CompactionEventRecord is one persisted context compaction event.
type CompactionEventRecord struct {
	ID                  string `json:"id"`
	SessionID           string `json:"sessionId"`
	Reason              string `json:"reason"`
	TokensBefore        int    `json:"tokensBefore"`
	TokensAfter         int    `json:"tokensAfter"`
	MessagesBefore      int    `json:"messagesBefore"`
	MessagesAfter       int    `json:"messagesAfter"`
	Tier                int    `json:"tier,omitempty"`
	ContextWindowTokens int    `json:"contextWindowTokens,omitempty"`
	ContextWindowSource string `json:"contextWindowSource,omitempty"`
	CacheReset          bool   `json:"cacheReset,omitempty"`
	StablePrefixTokens  int    `json:"stablePrefixTokens,omitempty"`
	PrefixHash          string `json:"prefixHash,omitempty"`
	CompactionEpoch     int    `json:"compactionEpoch,omitempty"`
	Timestamp           int64  `json:"timestamp"`
}

// SessionCompactionUsage aggregates compaction events for one session.
type SessionCompactionUsage struct {
	SessionID        string                  `json:"sessionId"`
	Title            string                  `json:"title"`
	SessionType      string                  `json:"sessionType"`
	Model            string                  `json:"model"`
	TotalCompactions int                     `json:"totalCompactions"`
	LastCompactionAt int64                   `json:"lastCompactionAt"`
	LastReason       string                  `json:"lastReason"`
	HasSummary       bool                    `json:"hasSummary"`
	SummaryLength    int                     `json:"summaryLength"`
	RecentEvents     []CompactionEventRecord `json:"recentEvents"`
}

// handleGetContextComposition returns the per-block context composition of the
// session's latest request (process-local snapshot for the disclosure panel).
func (s *Server) handleGetContextComposition(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionID")
	if _, ok := s.requestWorkspaceForSession(w, r, session.SessionID(sessionID)); !ok {
		return
	}
	comp := s.loopRunner.LastContextComposition(sessionID)
	if comp == nil {
		writeJSON(w, http.StatusOK, map[string]any{"sessionId": sessionID, "blocks": nil, "totalTokens": 0})
		return
	}
	writeJSON(w, http.StatusOK, comp)
}

// handleGetSessionCacheStats 获取单个会话的缓存统计
func (s *Server) handleGetSessionCacheStats(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionID")
	ws, ok := s.requestWorkspaceForSession(w, r, session.SessionID(sessionID))
	if !ok {
		return
	}

	// 获取会话信息
	sess, err := ws.Store.Get(session.SessionID(sessionID))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if sess == nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}

	// 获取所有消息
	messages, err := ws.Store.GetMessages(session.SessionID(sessionID), "", 10000)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var stats []CacheStats
	for _, msg := range messages {
		if msg.Info.Tokens == nil || msg.Info.Role != "assistant" {
			continue
		}

		// 优先使用消息记录的实际模型；旧消息无 model 字段时回退到会话最终模型
		msgModel := msg.Info.Model
		if msgModel == "" {
			msgModel = sess.Model
		}

		tokens := msg.Info.Tokens
		cacheHitRate := 0.0
		if tokens.Input > 0 {
			cacheHitRate = float64(tokens.CacheRead) / float64(tokens.Input)
		}

		stats = append(stats, CacheStats{
			SessionID:    string(msg.Info.SessionID),
			Model:        msgModel,
			Timestamp:    msg.Info.CreatedAt,
			InputTokens:  tokens.Input,
			OutputTokens: tokens.Output,
			CacheRead:    tokens.CacheRead,
			CacheWrite:   tokens.CacheWrite,
			CacheHitRate: cacheHitRate,
			TotalCost:    msg.Info.Cost,
			Duration:     0, // TODO: 需要记录请求耗时
		})
	}

	writeJSON(w, http.StatusOK, stats)
}

// handleGetSessionCacheSummary 获取会话缓存汇总
func (s *Server) handleGetSessionCacheSummary(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionID")
	ws, ok := s.requestWorkspaceForSession(w, r, session.SessionID(sessionID))
	if !ok {
		return
	}

	sess, err := ws.Store.Get(session.SessionID(sessionID))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if sess == nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}

	messages, err := ws.Store.GetMessages(session.SessionID(sessionID), "", 10000)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	summary := SessionCacheSummary{
		SessionID: sessionID,
		Title:     sess.Title,
		Model:     sess.Model,
	}

	var totalHitRates float64
	var hitRateCount int

	for _, msg := range messages {
		if msg.Info.Tokens == nil || msg.Info.Role != "assistant" {
			continue
		}

		tokens := msg.Info.Tokens
		summary.TotalRequests++
		summary.TotalInputTokens += tokens.Input
		summary.TotalOutputTokens += tokens.Output
		summary.TotalReasoningTokens += tokens.Reasoning
		summary.TotalCacheRead += tokens.CacheRead
		summary.TotalCacheWrite += tokens.CacheWrite
		summary.TotalCost += msg.Info.Cost

		if tokens.Input > 0 {
			hitRate := float64(tokens.CacheRead) / float64(tokens.Input)
			totalHitRates += hitRate
			hitRateCount++
		}

		if summary.FirstRequestAt == 0 || msg.Info.CreatedAt < summary.FirstRequestAt {
			summary.FirstRequestAt = msg.Info.CreatedAt
		}
		if msg.Info.CreatedAt > summary.LastRequestAt {
			summary.LastRequestAt = msg.Info.CreatedAt
		}
	}

	// Prefer weighted hit rate from API totals (ΣcacheRead / Σinput).
	if summary.TotalInputTokens > 0 {
		summary.AvgCacheHitRate = float64(summary.TotalCacheRead) / float64(summary.TotalInputTokens)
	} else if hitRateCount > 0 {
		summary.AvgCacheHitRate = totalHitRates / float64(hitRateCount)
	}

	writeJSON(w, http.StatusOK, summary)
}

// handleGetOverallCacheStats 获取整体缓存统计（含每个会话明细）
func (s *Server) handleGetOverallCacheStats(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}

	timeRange := r.URL.Query().Get("range")
	if timeRange == "" {
		timeRange = "week"
	}

	// 计算时间范围
	var cutoffTime int64
	now := time.Now().UnixMilli()
	switch timeRange {
	case "today":
		cutoffTime = now - 24*60*60*1000
	case "week":
		cutoffTime = now - 7*24*60*60*1000
	case "month":
		cutoffTime = now - 30*24*60*60*1000
	default:
		cutoffTime = 0
	}

	// 使用 ListAll 获取所有会话（包括编码和计划看板）
	sessions, err := ws.Store.ListAll(ws.Dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	overall := OverallCacheStats{
		TimeRange:          timeRange,
		TopModels:          []ModelUsage{},
		Sessions:           []SessionUsage{},
		CompactionSessions: []SessionCompactionUsage{},
	}

	modelStats := make(map[string]*ModelUsage)
	var totalHitRates float64

	for _, sess := range sessions {
		messages, err := ws.Store.GetMessages(sess.ID, "", 10000)
		if err != nil {
			continue
		}

		// 每个会话的消耗统计
		var sessUsage SessionUsage
		sessUsage.SessionID = string(sess.ID)
		sessUsage.Title = sess.Title
		sessUsage.Model = sess.Model

		// 确定会话类型标签
		switch sess.SessionType {
		case "plan":
			sessUsage.SessionType = "plan"
		default:
			sessUsage.SessionType = "coding"
		}

		sessHitRates := 0.0
		sessHitRateCount := 0

		hasData := false
		allTimeHasData := false
		for _, msg := range messages {
			if msg.Info.Tokens == nil || msg.Info.Role != "assistant" {
				continue
			}
			tokens := msg.Info.Tokens

			// 全时段累计：不受 range 时间过滤影响
			if !allTimeHasData {
				allTimeHasData = true
				overall.AllTime.TotalSessions++
			}
			overall.AllTime.TotalRequests++
			overall.AllTime.TotalInputTokens += tokens.Input
			overall.AllTime.TotalOutputTokens += tokens.Output
			overall.AllTime.TotalReasoningTokens += tokens.Reasoning
			overall.AllTime.TotalCacheRead += tokens.CacheRead
			overall.AllTime.TotalCacheWrite += tokens.CacheWrite
			overall.AllTime.TotalCost += msg.Info.Cost

			if cutoffTime > 0 && msg.Info.CreatedAt < cutoffTime {
				continue
			}

			hasData = true
			overall.TotalRequests++
			overall.TotalInputTokens += tokens.Input
			overall.TotalOutputTokens += tokens.Output
			overall.TotalReasoningTokens += tokens.Reasoning
			overall.TotalCacheRead += tokens.CacheRead
			overall.TotalCacheWrite += tokens.CacheWrite
			overall.TotalCost += msg.Info.Cost

			if tokens.Input > 0 {
				hitRate := float64(tokens.CacheRead) / float64(tokens.Input)
				totalHitRates += hitRate
				sessHitRates += hitRate
				sessHitRateCount++
			}

			// 累加到会话级统计
			sessUsage.TotalRequests++
			sessUsage.TotalInputTokens += tokens.Input
			sessUsage.TotalOutputTokens += tokens.Output
			sessUsage.TotalReasoningTokens += tokens.Reasoning
			sessUsage.TotalCacheRead += tokens.CacheRead
			sessUsage.TotalCacheWrite += tokens.CacheWrite
			sessUsage.TotalCost += msg.Info.Cost

			if sessUsage.FirstRequestAt == 0 || msg.Info.CreatedAt < sessUsage.FirstRequestAt {
				sessUsage.FirstRequestAt = msg.Info.CreatedAt
			}
			if msg.Info.CreatedAt > sessUsage.LastRequestAt {
				sessUsage.LastRequestAt = msg.Info.CreatedAt
			}

			// 按模型统计：优先使用消息记录的实际模型，旧消息回退到会话最终模型
			msgModel := msg.Info.Model
			if msgModel == "" {
				msgModel = sess.Model
			}
			if _, exists := modelStats[msgModel]; !exists {
				winTokens, winSource := s.resolveModelContextWindow(msgModel)
				modelStats[msgModel] = &ModelUsage{
					Model:               msgModel,
					ContextWindowTokens: winTokens,
					ContextWindowSource: winSource,
				}
			}
			ms := modelStats[msgModel]
			ms.RequestCount++
			ms.TotalInputTokens += tokens.Input
			ms.TotalOutputTokens += tokens.Output
			ms.TotalReasoningTokens += tokens.Reasoning
			ms.TotalCacheRead += tokens.CacheRead
			ms.TotalCacheWrite += tokens.CacheWrite
			if tokens.Input > 0 {
				ms.CacheHitRate += float64(tokens.CacheRead) / float64(tokens.Input)
			}
			ms.TotalCost += msg.Info.Cost
		}

		if hasData {
			overall.TotalSessions++
			if sessUsage.TotalInputTokens > 0 {
				sessUsage.AvgCacheHitRate = float64(sessUsage.TotalCacheRead) / float64(sessUsage.TotalInputTokens)
			} else if sessHitRateCount > 0 {
				sessUsage.AvgCacheHitRate = sessHitRates / float64(sessHitRateCount)
			}
			overall.Sessions = append(overall.Sessions, sessUsage)
		}
	}

	if overall.TotalInputTokens > 0 {
		overall.AvgCacheHitRate = float64(overall.TotalCacheRead) / float64(overall.TotalInputTokens)
	} else if overall.TotalRequests > 0 {
		overall.AvgCacheHitRate = totalHitRates / float64(overall.TotalRequests)
	}

	// 转换模型统计 — CacheHitRate for models stays as mean of per-request rates
	// unless we track totals; keep existing mean for model cards.
	for _, ms := range modelStats {
		if ms.RequestCount > 0 {
			ms.CacheHitRate = ms.CacheHitRate / float64(ms.RequestCount)
		}
		overall.TopModels = append(overall.TopModels, *ms)
	}

	overall.TotalCompactions, overall.CompactionSessions = s.buildCompactionStats(ws, sessions, cutoffTime)
	var allTimeCompactions []SessionCompactionUsage
	overall.AllTime.TotalCompactions, allTimeCompactions = s.buildCompactionStats(ws, sessions, 0)
	overall.AllTime.CompactionSessions = len(allTimeCompactions)

	if overall.AllTime.TotalInputTokens > 0 {
		overall.AllTime.AvgCacheHitRate = float64(overall.AllTime.TotalCacheRead) / float64(overall.AllTime.TotalInputTokens)
	}

	writeJSON(w, http.StatusOK, overall)
}

// resolveModelContextWindow returns the effective window for monitoring display.
// Uses override + well-known catalog + heuristics (no live Provider /models calls).
func (s *Server) resolveModelContextWindow(modelID string) (tokens int, source string) {
	if modelID == "" {
		return 0, ""
	}
	override := 0
	providerMeta := 0
	providerID := ""
	if s.globalDB != nil {
		if pref, ok, err := session.GetModelPreference(s.globalDB, modelID); err == nil && ok {
			override = pref.ContextWindowTokens
		}
		if cap, ok, err := session.GetModelCapability(s.globalDB, modelID); err == nil && ok && cap.ContextWindowTokens > 0 {
			providerMeta = cap.ContextWindowTokens
			if cap.ContextWindowSource != "" {
				source = cap.ContextWindowSource
			}
		}
	}
	if s.registry != nil {
		if p := s.registry.ResolveProvider(modelID); p != nil {
			providerID = p.ID()
		}
	}
	res := provider.ResolveContextWindow(provider.ResolveContextWindowInput{
		ModelID:      modelID,
		ProviderID:   providerID,
		Override:     override,
		ProviderMeta: providerMeta,
		CatalogExact: provider.CatalogExactContextWindow(modelID),
	})
	if override > 0 || source == "" {
		source = res.Source
	}
	return res.Tokens, source
}

const maxRecentCompactionEventsPerSession = 5

func (s *Server) buildCompactionStats(ws *WorkspaceHandle, sessions []*session.Session, cutoffTime int64) (int, []SessionCompactionUsage) {
	events, err := ws.Store.ListCompactionEvents(ws.Dir, cutoffTime)
	if err != nil {
		return 0, []SessionCompactionUsage{}
	}
	if len(events) == 0 {
		return 0, []SessionCompactionUsage{}
	}

	sessionMeta := make(map[string]*session.Session, len(sessions))
	for _, sess := range sessions {
		sessionMeta[string(sess.ID)] = sess
	}

	type agg struct {
		usage SessionCompactionUsage
	}
	bySession := make(map[string]*agg)

	for _, ev := range events {
		sid := string(ev.SessionID)
		a, ok := bySession[sid]
		if !ok {
			meta := sessionMeta[sid]
			title := ""
			model := ""
			sessionType := "coding"
			hasSummary := false
			summaryLen := 0
			if meta != nil {
				title = meta.Title
				model = meta.Model
				if meta.SessionType == "plan" {
					sessionType = "plan"
				}
				hasSummary = meta.CompactionSummary != ""
				summaryLen = len(meta.CompactionSummary)
			}
			a = &agg{usage: SessionCompactionUsage{
				SessionID:     sid,
				Title:         title,
				SessionType:   sessionType,
				Model:         model,
				HasSummary:    hasSummary,
				SummaryLength: summaryLen,
			}}
			bySession[sid] = a
		}

		a.usage.TotalCompactions++
		if a.usage.LastCompactionAt == 0 || ev.CreatedAt > a.usage.LastCompactionAt {
			a.usage.LastCompactionAt = ev.CreatedAt
			a.usage.LastReason = ev.Reason
		}
		if len(a.usage.RecentEvents) < maxRecentCompactionEventsPerSession {
			a.usage.RecentEvents = append(a.usage.RecentEvents, CompactionEventRecord{
				ID:                  string(ev.ID),
				SessionID:           sid,
				Reason:              ev.Reason,
				TokensBefore:        ev.TokensBefore,
				TokensAfter:         ev.TokensAfter,
				MessagesBefore:      ev.MessagesBefore,
				MessagesAfter:       ev.MessagesAfter,
				Tier:                ev.Tier,
				ContextWindowTokens: ev.ContextWindowTokens,
				ContextWindowSource: ev.ContextWindowSource,
				CacheReset:          ev.CacheReset,
				StablePrefixTokens:  ev.StablePrefixTokens,
				PrefixHash:          ev.PrefixHash,
				CompactionEpoch:     ev.CompactionEpoch,
				Timestamp:           ev.CreatedAt,
			})
		}
	}

	total := len(events)
	result := make([]SessionCompactionUsage, 0, len(bySession))
	for _, a := range bySession {
		result = append(result, a.usage)
	}

	// Sort by last compaction time descending.
	sort.Slice(result, func(i, j int) bool {
		return result[i].LastCompactionAt > result[j].LastCompactionAt
	})

	return total, result
}
