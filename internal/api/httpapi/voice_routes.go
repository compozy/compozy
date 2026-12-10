package httpapi

import "github.com/gin-gonic/gin"

func registerVoiceRoutes(api gin.IRouter, handlers *Handlers) {
	voice := api.Group("/voice")
	voice.GET("", handlers.GetVoiceStatus)
	voice.POST("/transcriptions", handlers.TranscribeVoice)
}
