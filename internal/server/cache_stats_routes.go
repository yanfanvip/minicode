package server

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

// CacheStats 缓存统计数据
type CacheStats struct {
	SessionID      string  `json:"sessionId"`
	Model          string  `json:"model"`
	Timestamp      int64   `json:"timestamp"`
	InputTokens    int     `json:"inputTokens"`
	OutputTokens   int     `json:"outputTokens"`
	CacheRead      int     `json:"cacheRead"`
	CacheWrite     int     `json:"cacheWrite"`
	CacheHitRate   float64 `json:"cacheHitRate"` // 缓存命中率 = cacheRead / inputTokens
	TotalCost      float64 `json:"totalCost"`
	Duration       int64   `json:"duration"` // 请求耗时(毫秒)
}

// SessionCacheSummary 会话缓存汇总
type SessionCacheSummary struct {
	SessionID        string  `json:"sessionId"`
	Title            string  `json:"title"`
	Model            string  `json:"model"`
	TotalRequests    int     `json:"totalRequests"`
	TotalInputTokens int     `json:"totalInputTokens"`
	TotalOutputTokens int    `json:"totalOutputTokens"`
	TotalCacheRead   int     `json:"totalCacheRead"`
	TotalCacheWrite  int     `json:"totalCacheWrite"`
	AvgCacheHitRate  float64 `json:"avgCacheHitRate"`
	TotalCost        float64 `json:"totalCost"`
	TotalDuration    int64   `json:"totalDuration"`
	FirstRequestAt   int64   `json:"firstRequestAt"`
	LastRequestAt    int64   `json:"lastRequestAt"`
}

// OverallCacheStats 整体统计
type OverallCacheStats struct {
	TotalSessions      int     `json:"totalSessions"`
	TotalRequests      int     `json:"totalRequests"`
	TotalInputTokens   int     `json:"totalInputTokens"`
	TotalOutputTokens  int     `json:"totalOutputTokens"`
	TotalCacheRead     int     `json:"totalCacheRead"`
	TotalCacheWrite    int     `json:"totalCacheWrite"`
	AvgCacheHitRate    float64 `json:"avgCacheHitRate"`
	TotalCost          float64 `json:"totalCost"`
	TimeRange          string  `json:"timeRange"` // "today", "week", "month", "all"
	TopModels          []ModelUsage `json:"topModels"`
	HourlyDistribution []HourlyStat `json:"hourlyDistribution"`
}

type ModelUsage struct {
	Model         string  `json:"model"`
	RequestCount  int     `json:"requestCount"`
	CacheHitRate  float64 `json:"cacheHitRate"`
	TotalCost     float64 `json:"totalCost"`
}

type HourlyStat struct {
	Hour         int     `json:"hour"` // 0-23
	RequestCount int     `json:"requestCount"`
	CacheHitRate float64 `json:"cacheHitRate"`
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

		tokens := msg.Info.Tokens
		cacheHitRate := 0.0
		if tokens.Input > 0 {
			cacheHitRate = float64(tokens.CacheRead) / float64(tokens.Input)
		}

		stats = append(stats, CacheStats{
			SessionID:    string(msg.Info.SessionID),
			Model:        sess.Model,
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

	if hitRateCount > 0 {
		summary.AvgCacheHitRate = totalHitRates / float64(hitRateCount)
	}

	writeJSON(w, http.StatusOK, summary)
}

// handleGetOverallCacheStats 获取整体缓存统计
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

	sessions, err := ws.Store.List(ws.Dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	overall := OverallCacheStats{
		TimeRange: timeRange,
	}

	modelStats := make(map[string]*ModelUsage)
	hourlyStats := make(map[int]*HourlyStat)
	var totalHitRates float64

	for _, sess := range sessions {
		messages, err := ws.Store.GetMessages(sess.ID, "", 10000)
		if err != nil {
			continue
		}

		hasData := false
		for _, msg := range messages {
			if msg.Info.Tokens == nil || msg.Info.Role != "assistant" {
				continue
			}
			if cutoffTime > 0 && msg.Info.CreatedAt < cutoffTime {
				continue
			}

			hasData = true
			tokens := msg.Info.Tokens
			overall.TotalRequests++
			overall.TotalInputTokens += tokens.Input
			overall.TotalOutputTokens += tokens.Output
			overall.TotalCacheRead += tokens.CacheRead
			overall.TotalCacheWrite += tokens.CacheWrite
			overall.TotalCost += msg.Info.Cost

			if tokens.Input > 0 {
				hitRate := float64(tokens.CacheRead) / float64(tokens.Input)
				totalHitRates += hitRate
			}

			// 按模型统计
			if _, exists := modelStats[sess.Model]; !exists {
				modelStats[sess.Model] = &ModelUsage{
					Model: sess.Model,
				}
			}
			ms := modelStats[sess.Model]
			ms.RequestCount++
			if tokens.Input > 0 {
				ms.CacheHitRate += float64(tokens.CacheRead) / float64(tokens.Input)
			}
			ms.TotalCost += msg.Info.Cost

			// 按小时统计
			t := time.UnixMilli(msg.Info.CreatedAt)
			hour := t.Hour()
			if _, exists := hourlyStats[hour]; !exists {
				hourlyStats[hour] = &HourlyStat{Hour: hour}
			}
			hs := hourlyStats[hour]
			hs.RequestCount++
			if tokens.Input > 0 {
				hs.CacheHitRate += float64(tokens.CacheRead) / float64(tokens.Input)
			}
		}

		if hasData {
			overall.TotalSessions++
		}
	}

	if overall.TotalRequests > 0 {
		overall.AvgCacheHitRate = totalHitRates / float64(overall.TotalRequests)
	}

	// 转换模型统计
	for _, ms := range modelStats {
		if ms.RequestCount > 0 {
			ms.CacheHitRate = ms.CacheHitRate / float64(ms.RequestCount)
		}
		overall.TopModels = append(overall.TopModels, *ms)
	}

	// 转换小时统计
	for _, hs := range hourlyStats {
		if hs.RequestCount > 0 {
			hs.CacheHitRate = hs.CacheHitRate / float64(hs.RequestCount)
		}
		overall.HourlyDistribution = append(overall.HourlyDistribution, *hs)
	}

	writeJSON(w, http.StatusOK, overall)
}
