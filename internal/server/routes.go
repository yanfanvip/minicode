package server

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

func (s *Server) routes() http.Handler {
	inner := s.routesHandler()
	if s.webRoot == "" {
		return inner
	}

	root := chi.NewRouter()
	assets := s.staticAssetHandler()
	root.Mount(s.webRoot, inner)
	root.Handle("/assets/*", assets)
	root.Handle("/favicon.svg", assets)
	root.Handle("/favicon.ico", assets)
	root.Get("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, s.webRoot+"/", http.StatusFound)
	})
	return root
}

func (s *Server) routesHandler() http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(httpAccessLogger)
	r.Use(middleware.Recoverer)
	r.Use(corsMiddleware)
	r.Use(gzipCompression)
	r.Use(securityHeaders)

	r.Route("/api", func(r chi.Router) {
		r.Get("/event", s.handleEvent)
		r.Get("/event/ws", s.handleEventWS)
		r.Get("/terminal/ws", s.handleTerminalWS)
		r.Delete("/terminal/sessions/{id}", s.handleDeleteTerminalSession)
		r.Get("/path", s.handlePath)
		r.Get("/version", s.handleVersion)
		r.Get("/agent", s.handleAgents)
		r.Get("/models", s.handleModels)
		r.Post("/models/refresh", s.handleModelsRefresh)
		r.Get("/config", s.handleConfig)
		r.Get("/mode", s.handleMode)
		r.Get("/running-sessions", s.handleRunningSessions)

		r.Post("/models/preference", s.handleSetModelPreference)
		r.Delete("/models/preference/{id}", s.handleDeleteModelPreference)
		r.Post("/models/capability/clear", s.handleClearModelCapability)

		r.Get("/theme", s.handleGetTheme)
		r.Post("/theme", s.handleSetTheme)
		r.Delete("/theme/{directory}", s.handleDeleteTheme)

		r.Get("/memory/config", s.handleGetMemoryConfig)
		r.Post("/memory/config", s.handleSetMemoryConfig)

		r.Get("/summarizer/config", s.handleGetSummarizerConfig)
		r.Post("/summarizer/config", s.handleSetSummarizerConfig)

		r.Get("/history/config", s.handleGetHistoryConfig)
		r.Post("/history/config", s.handleSetHistoryConfig)

		r.Get("/callgraph/agent-config", s.handleGetCallGraphAgentConfig)
		r.Post("/callgraph/agent-config", s.handleSetCallGraphAgentConfig)

		r.Get("/search/config", s.handleGetSearchConfig)
		r.Post("/search/config", s.handleSetSearchConfig)

		r.Get("/mcp/config", s.handleGetMCPConfig)
		r.Post("/mcp/config", s.handleSetMCPConfig)
		r.Post("/mcp/config/validate", s.handleValidateMCPConfig)
		r.Post("/mcp/config/refresh", s.handleRefreshMCPConfig)

		r.Get("/skills", s.handleListSkills)
		r.Post("/skills/install", s.handleInstallSkills)
		r.Post("/skills/upload", s.handleUploadSkill)
		r.Delete("/skills/{name}", s.handleDeleteSkill)

		r.Get("/providers/config", s.handleGetProviderConfigs)
		r.Post("/providers/config", s.handleCreateCustomProvider)
		r.Post("/providers/config/*", s.handleProviderConfigWildcardPost)
		r.Delete("/providers/config/*", s.handleDeleteProviderConfig)

		r.Get("/pricing", s.handleGetPricing)

		r.Route("/session", func(r chi.Router) {
			r.Get("/", s.handleListSessions)
			r.Post("/", s.handleCreateSession)

			r.Route("/{sessionID}", func(r chi.Router) {
				r.Get("/", s.handleGetSession)
				r.Patch("/", s.handleUpdateSession)
				r.Delete("/", s.handleDeleteSession)
				r.Post("/abort", s.handleAbortSession)
				r.Post("/tool/{callID}/cancel", s.handleCancelToolCall)
				r.Get("/status", s.handleSessionStatus)
				r.Post("/prompt", s.handlePrompt)
				r.Post("/retry", s.handleRetryPrompt)
				r.Get("/prompt-queue", s.handleListPromptQueue)
				r.Post("/prompt-queue", s.handleEnqueuePrompt)
				r.Patch("/prompt-queue/{itemID}", s.handleUpdatePromptQueueItem)
				r.Delete("/prompt-queue/{itemID}", s.handleDeletePromptQueueItem)
				r.Post("/prompt-queue/{itemID}/send-now", s.handleSendNowPromptQueueItem)
				r.Post("/upload", s.handleUploadFile)
				r.Get("/message", s.handleGetMessages)
				r.Get("/message/user-prompts", s.handleGetUserPrompts)
				r.Get("/message/{messageID}", s.handleGetMessage)
				r.Post("/permission/{permissionID}", s.handlePermissionReply)
				// callId is in JSON body (tool call ids may contain '/' which breaks path params).
				r.Post("/ask-user", s.handleAskUserReply)
				// Cache monitoring routes
				r.Get("/cache-stats", s.handleGetSessionCacheStats)
				r.Get("/cache-summary", s.handleGetSessionCacheSummary)
				// Context disclosure panel: per-block composition of the latest request.
				r.Get("/context-composition", s.handleGetContextComposition)
				// TODO panel: running progress + open checklist of the project directory.
				r.Get("/todo", s.handleGetSessionTodo)
			})
		})

		r.Route("/plans", func(r chi.Router) {
			r.Get("/", s.handleListPlans)
			r.Post("/", s.handleCreatePlan)
			r.Route("/{planID}", func(r chi.Router) {
				r.Get("/", s.handleGetPlan)
				r.Patch("/", s.handleUpdatePlan)
				r.Delete("/", s.handleDeletePlan)
				r.Post("/lock", s.handleLockPlan)
				r.Post("/breakdown/retry", s.handleRetryBreakdown)
				r.Post("/integration/retry", s.handleRetryPlanIntegrationMerge)
				r.Post("/abort", s.handleAbortPlan)
				r.Post("/prompt", s.handlePlanPrompt)
				r.Post("/retry", s.handlePlanRetry)
				r.Get("/message", s.handleGetPlanMessages)
				r.Get("/message/{messageID}", s.handleGetPlanMessage)
				r.Get("/document", s.handleGetPlanDocument)
				r.Get("/export", s.handleExportPlan)
				r.Get("/tasks", s.handleListTasks)
				r.Post("/tasks", s.handleCreateTasks)
			})
		})

		r.Route("/tasks", func(r chi.Router) {
			r.Route("/{taskID}", func(r chi.Router) {
				r.Get("/", s.handleGetTask)
				r.Patch("/", s.handleUpdateTask)
				r.Post("/start", s.handleStartTask)
				r.Post("/complete", s.handleCompleteTask)
				r.Post("/merge", s.handleRetryChainMerge)
				r.Post("/fail", s.handleFailTask)
				r.Post("/retry", s.handleRetryTask)
				r.Post("/rerun", s.handleRerunTask)
			})
		})

		r.Route("/notes", func(r chi.Router) {
			r.Get("/", s.handleListNotes)
			r.Post("/", s.handleCreateNote)
			r.Post("/transform", s.handleTransformText)
			r.Route("/{noteID}", func(r chi.Router) {
				r.Get("/", s.handleGetNote)
				r.Patch("/", s.handleUpdateNote)
				r.Delete("/", s.handleDeleteNote)
				r.Get("/versions", s.handleListNoteVersions)
				r.Get("/export", s.handleExportNote)
			})
		})

		r.Get("/vcs", s.handleVCS)

		// Call graph explorer
		r.Route("/callgraph", func(r chi.Router) {
			r.Get("/stats", s.handleCallGraphStats)
			r.Get("/nodes", s.handleCallGraphNodes)
			r.Get("/edges", s.handleCallGraphEdges)
			r.Get("/nodes/{nodeID}", s.handleCallGraphNodeDetail)
			r.Get("/search", s.handleCallGraphSearch)
			r.Get("/build", s.handleCallGraphBuildStatus)
			r.Post("/build", s.handleBuildCallGraph)
			r.Get("/model", s.handleGetCallGraphModel)
			r.Post("/model", s.handleSetCallGraphModel)
			// Semantic-index backed graph: carries kind/visibility/reachability.
			r.Get("/graph", s.handleSemanticGraph)
			r.Get("/unreferenced", s.handleSemanticUnreferenced)
			r.Get("/module", s.handleSemanticModule)
		})

		// Cache monitoring
		r.Get("/cache-stats/overall", s.handleGetOverallCacheStats)

		// File explorer
		r.Route("/files", func(r chi.Router) {
			r.Get("/entries", s.handleListFileEntries)
			r.Get("/stat", s.handleGetFileStat)
			r.Get("/content", s.handleGetFileContent)
			r.Put("/content", s.handleSaveFileContent)
			r.Delete("/entry", s.handleDeleteFile)
			r.Post("/move", s.handleMoveFile)
			r.Get("/search", s.handleSearchFiles)
		})

		// Doc index
		r.Route("/docindex", func(r chi.Router) {
			r.Get("/build", s.handleDocIndexBuildStatus)
			r.Post("/build", s.handleBuildDocIndex)
			r.Get("/docs", s.handleListIndexedDocs)
			r.Get("/doc", s.handleGetIndexedDoc)
			r.Post("/search", s.handleDocIndexSearch)
			r.Get("/excludes", s.handleListExcludes)
			r.Post("/excludes", s.handleAddExclude)
			r.Delete("/excludes/{id}", s.handleDeleteExclude)
		})

	})

	// Serve embedded web UI (or placeholder for dev)
	s.serveStatic(r)

	return r
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Headers", "Content-Type, x-minicode-directory, workspace")
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
