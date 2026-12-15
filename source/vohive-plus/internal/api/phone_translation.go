package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/yibaiba/hideck/internal/calltranslate"
)

func (s *Server) handleLocalTranslationStatus(c *gin.Context) {
	if !s.requirePhone(c) {
		return
	}
	c.JSON(http.StatusOK, calltranslate.LocalStatus(c.Request.Context()))
}

// Translation is an authenticated global preference, explicitly labelled as
// affecting browser and Groundwire calls. It does not acquire a media lease.
func (s *Server) handlePhoneTranslation(c *gin.Context) {
	if !s.requirePhone(c) {
		return
	}
	if c.Request.Method == http.MethodGet {
		c.JSON(http.StatusOK, s.phone.TranslationSettings())
		return
	}
	var update calltranslate.Update
	if !decodePhoneJSON(c, &update) {
		return
	}
	result, err := s.phone.UpdateTranslation(update)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, result)
}
