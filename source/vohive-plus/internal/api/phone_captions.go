package api

import (
	"github.com/gin-gonic/gin"
	"github.com/yibaiba/hideck/internal/callcaption"
	"net/http"
)

func (s *Server) handlePhoneCaptionLocal(c *gin.Context) {
	if !s.requirePhone(c) {
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, callcaption.LocalStatus(c.Request.Context()))
}

func (s *Server) handlePhoneCaptions(c *gin.Context) {
	if !s.requirePhone(c) {
		return
	}
	c.Header("Cache-Control", "no-store")
	if c.Request.Method == http.MethodGet {
		c.JSON(http.StatusOK, s.phone.CaptionSettings())
		return
	}
	var u callcaption.Update
	if !decodePhoneJSON(c, &u) {
		return
	}
	if u.Enabled && s.phone.TranslationSettings().Enabled {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请先关闭语音互译，再开启实时字幕"})
		return
	}
	view, e := s.phone.UpdateCaptions(u)
	if e != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": e.Error()})
		return
	}
	c.JSON(http.StatusOK, view)
}
func (s *Server) handlePhoneCaptionTranscript(c *gin.Context) {
	if !s.requirePhone(c) {
		return
	}
	c.Header("Cache-Control", "no-store")
	if c.Request.Method == http.MethodDelete {
		s.phone.ClearCaptions()
	}
	c.JSON(http.StatusOK, s.phone.CaptionTranscript())
}
