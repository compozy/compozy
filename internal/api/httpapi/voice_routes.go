package httpapi

import "github.com/gin-gonic/gin"

func registerVoiceRoutes(api gin.IRouter, handlers *Handlers) {
	voice := api.Group("/voice")
	voice.GET("", handlers.GetVoiceStatus)
	voice.POST("/transcriptions", handlers.TranscribeVoice)
	voice.GET("/local-model", handlers.GetVoiceLocalModel)
	voice.POST("/local-model", handlers.DownloadVoiceLocalModel)
	voice.DELETE("/local-model", handlers.RemoveVoiceLocalModel)
	voice.GET("/local-model/files/*file", sameOriginFetchGuard, handlers.ReadVoiceLocalModelFile)
}
