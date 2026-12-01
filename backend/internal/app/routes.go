package app

import (
	"net/http"

	"ai-bot/backend/internal/webui"
	"github.com/gin-gonic/gin"
)

// Router 按业务域集中挂载全部 HTTP 路由，避免与业务实现混杂。
func (a *App) Router() http.Handler {
	r := gin.New()
	r.Use(gin.Recovery(), a.requestLog())

	// 公开端点：健康检查、临时静态网页、QQ 回调入口
	r.GET("/healthz", func(c *gin.Context) { ok(c, gin.H{"status": "ok"}) })
	r.GET("/p/:id", a.scheduledWebPage)
	r.POST("/callbacks/qq/:botId", a.qqWebhook)

	api := r.Group("/api")
	api.POST("/auth/login", a.login)
	api.POST("/auth/logout", a.logout)

	auth := api.Group("")
	auth.Use(a.requireAuth())

	a.registerAuthAndSystemRoutes(auth)
	a.registerBotAndModelRoutes(auth)
	a.registerConversationAndCommunityRoutes(auth)
	a.registerKnowledgeAndLearningRoutes(auth)
	a.registerMemoryAndHandoffRoutes(auth)
	a.registerAgentStudioAndEvalRoutes(auth)

	r.NoRoute(gin.WrapH(webui.Handler()))
	return r
}

func (a *App) registerAuthAndSystemRoutes(auth *gin.RouterGroup) {
	auth.GET("/auth/me", a.me)
	auth.PUT("/auth/password", a.changePassword)
	auth.GET("/events", a.adminSocket)

	auth.GET("/system/overview", a.overview)
	auth.GET("/system/settings", a.getSystemSettings)
	auth.PUT("/system/settings", a.putSystemSettings)
	auth.GET("/system/costs", a.costs)
	auth.POST("/system/dismiss-failed", a.dismissFailed)
	auth.POST("/system/dismiss-failed/:id", a.dismissFailed)
	auth.POST("/system/retry-failed", a.retryFailedTasks)
	auth.GET("/system/alerts", a.listAlerts)
	auth.POST("/system/alerts/ack", a.ackAlerts)
	a.proxyRoutes(auth)
}

func (a *App) registerBotAndModelRoutes(auth *gin.RouterGroup) {
	a.supportRoutes(auth)
	a.operatorRoutes(auth)
	auth.GET("/bots", a.listBots)
	auth.POST("/bots", a.saveBot)
	auth.PUT("/bots/:id", a.saveBot)
	auth.DELETE("/bots/:id", a.deleteBot)

	auth.GET("/model-provider-presets", func(c *gin.Context) { ok(c, modelProviderPresets) })
	auth.GET("/model-profiles", a.listModels)
	auth.POST("/model-profiles", a.saveModel)
	auth.POST("/model-profiles/discover", a.discoverModels)
	auth.PUT("/model-profiles/:id", a.saveModel)
	auth.DELETE("/model-profiles/:id", a.deleteModel)
	auth.POST("/model-profiles/:id/test", a.testModel)
}

func (a *App) registerConversationAndCommunityRoutes(auth *gin.RouterGroup) {
	a.scheduledPostRoutes(auth)
	a.guardRoutes(auth)

	auth.POST("/mention-names", a.mentionNames)
	auth.GET("/conversations", a.listConversations)
	auth.GET("/conversations/:id", a.getConversation)
	auth.PUT("/conversations/:id", a.updateConversation)
	auth.DELETE("/conversations/:id", a.deleteConversation)
	auth.GET("/conversations/:id/chat", a.chatHistory)
	auth.GET("/conversations/:id/staff-learning", a.getStaffLearning)
	auth.POST("/conversations/:id/staff-learning", a.startStaffLearning)
	auth.POST("/conversations/:id/staff-learning/apply", a.applyStaffLearning)
	auth.GET("/conversations/:id/delivery/options", a.qqDeliveryOptions)
	auth.GET("/conversations/:id/delivery/assets", a.qqAssets)
	auth.POST("/conversations/:id/delivery/upload", a.qqUpload)
	auth.POST("/conversations/:id/delivery/send", a.qqQueue)
	auth.GET("/conversations/:id/qq/:section", a.qqGroupRead)
	auth.POST("/conversations/:id/qq/:section", a.qqGroupAction)
	auth.POST("/conversations/:id/name/sync", a.syncGroupName)
	auth.POST("/conversations/:id/members/sync", a.syncGroupMembers)
	auth.GET("/conversations/:id/members", a.listMembers)
	auth.PUT("/conversations/:id/members/:userId", a.updateMember)
	auth.GET("/conversations/:id/summaries", a.getSummary)

	auth.GET("/blocked-users", a.listBlockedUsers)
	auth.POST("/blocked-users", a.addBlockedUser)
	auth.DELETE("/blocked-users/:id", a.deleteBlockedUser)

	auth.GET("/messages", a.listMessages)
	auth.GET("/messages/:id", a.getMessage)
	auth.DELETE("/messages/:id", a.deleteMessage)
	auth.GET("/messages/:id/attachments/:index", a.getMessageAttachment)
	auth.POST("/messages/:id/reply", a.humanReply)
	auth.POST("/messages/:id/feedback", a.createFeedback)
}

func (a *App) registerKnowledgeAndLearningRoutes(auth *gin.RouterGroup) {
	auth.GET("/knowledge-bases", a.listKBs)
	auth.POST("/knowledge-bases", a.createKB)
	auth.POST("/knowledge-bases/import", a.importKnowledge)
	auth.GET("/knowledge-bases/:id/export", a.exportKnowledge)
	auth.GET("/knowledge-bases/:id", a.getKB)
	auth.GET("/knowledge-bases/:id/map", a.getKBMap)
	auth.PUT("/knowledge-bases/:id/chunk-settings", a.updateKBChunkSettings)
	auth.POST("/knowledge-bases/:id/preview-chunks", a.previewKBChunks)
	auth.GET("/knowledge-bases/:id/documents/:documentId/chunks", a.listDocumentChunks)
	auth.POST("/knowledge-bases/:id/documents/:documentId/chunks", a.createDocumentChunk)
	auth.PUT("/knowledge-bases/:id/documents/:documentId/chunks/:chunkId", a.updateDocumentChunk)
	auth.DELETE("/knowledge-bases/:id/documents/:documentId/chunks/:chunkId", a.deleteDocumentChunk)
	auth.DELETE("/knowledge-bases/:id", a.deleteKB)
	auth.POST("/knowledge-bases/:id/documents", a.uploadDocument)
	auth.DELETE("/knowledge-bases/:id/documents/:documentId", a.deleteDocument)
	auth.DELETE("/knowledge-bases/:id/documents/:documentId/index", a.deleteDocumentIndex)
	auth.POST("/knowledge-bases/:id/documents/:documentId/retry", a.retryDocument)
	auth.GET("/knowledge-bases/:id/chunks/:chunkId/image", a.knowledgeImage)
	auth.PUT("/knowledge-bases/:id/embedding-profile", a.changeKnowledgeProfile)
	auth.POST("/knowledge-bases/:id/search", a.searchKB)

	auth.GET("/feedback", a.listFeedback)
	auth.POST("/feedback/read", a.markFeedbackRead)
	auth.POST("/learning/:collection/bulk-delete", a.bulkDeleteLearning)
	auth.GET("/learning/stats", a.learningStats)
	auth.GET("/knowledge/candidates", a.listCandidates)
	auth.POST("/knowledge/candidates/:id/approve", a.approveCandidateAPI)
	auth.POST("/knowledge/candidates/:id/reject", a.rejectCandidate)
	auth.GET("/knowledge/entries/:id/materials/:materialId", a.materialPreview("knowledge_entries"))
	auth.GET("/knowledge/candidates/:id/materials/:materialId", a.materialPreview("knowledge_candidates"))
	auth.GET("/knowledge/entries", a.listEntries)
	auth.POST("/knowledge/entries", a.createEntryAPI)
	auth.PUT("/knowledge/entries/:id", a.updateEntryAPI)
	auth.DELETE("/knowledge/entries/:id", a.deleteEntryAPI)
	auth.GET("/knowledge/gaps", a.listGaps)
	auth.POST("/knowledge/gaps/:id/answer", a.answerGap)
	auth.POST("/knowledge/gaps/:id/ignore", a.ignoreGap)
}

func (a *App) registerMemoryAndHandoffRoutes(auth *gin.RouterGroup) {
	auth.GET("/memories", a.listMemories)
	auth.PUT("/memories/:id", a.updateMemory)
	auth.DELETE("/memories/:id", a.deleteMemory)

	auth.GET("/subjects", a.listSubjects)
	auth.GET("/subjects/:id", a.getSubject)
	auth.PUT("/subjects/:id", a.updateSubject)
	auth.DELETE("/subjects/:id", a.deleteSubject)
	auth.POST("/subjects/merge", a.mergeSubjectsAPI)
	auth.POST("/subjects/:id/unlink", a.unlinkSubjectAPI)
	auth.POST("/subjects/:id/reflect", a.triggerSubjectReflectionAPI)

	auth.GET("/conversations/:id/group-memories", a.listGroupMemoriesAPI)
	auth.POST("/conversations/:id/group-memories/digest", a.triggerGroupDigestAPI)
	auth.DELETE("/group-memories/:id", a.deleteGroupMemoryAPI)

	auth.GET("/proactive-triggers", a.listProactiveTriggersAPI)
	auth.DELETE("/proactive-triggers/:id", a.cancelProactiveTriggerAPI)

	auth.GET("/handoffs", a.listHandoffs)
	auth.POST("/handoffs/:id/claim", a.claimHandoff)
	auth.POST("/handoffs/:id/resolve", a.resolveHandoff)
}

func (a *App) registerAgentStudioAndEvalRoutes(auth *gin.RouterGroup) {
	auth.GET("/agent/settings", a.getAgentSettings)
	auth.PUT("/agent/settings", a.putAgentSettings)

	auth.GET("/skills", a.listSkills)
	auth.POST("/skills", a.saveSkill)
	auth.PUT("/skills/:id", a.saveSkill)
	auth.DELETE("/skills/:id", a.deleteSkill)

	auth.GET("/tools", a.listTools)
	auth.POST("/tools", a.saveTool)
	auth.PUT("/tools/:id", a.saveTool)
	auth.DELETE("/tools/:id", a.deleteTool)
	auth.POST("/tools/:id/test", a.testTool)

	auth.GET("/eval/cases", a.listEvalCases)
	auth.POST("/eval/cases", a.saveEvalCase)
	auth.PUT("/eval/cases/:id", a.saveEvalCase)
	auth.DELETE("/eval/cases/:id", a.deleteEvalCase)
	auth.POST("/eval/cases/from-entries", a.evalCasesFromEntries)
	auth.GET("/eval/runs", a.listEvalRuns)
	auth.POST("/eval/runs", a.createEvalRun)
	auth.GET("/eval/runs/:id/results", a.getEvalRun)
}
