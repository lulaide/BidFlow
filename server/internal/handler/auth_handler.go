package handler

import (
	"net/http"
	"strconv"
	"time"

	"bidflow/internal/model"
	"bidflow/internal/service"
	"github.com/gin-gonic/gin"
)

type AuthHandler struct {
	auth         *service.AuthService
	sessionTTL   time.Duration
	cookieSecure bool
}

func NewAuthHandler(auth *service.AuthService, sessionTTL time.Duration, cookieSecure bool) *AuthHandler {
	return &AuthHandler{
		auth:         auth,
		sessionTTL:   sessionTTL,
		cookieSecure: cookieSecure,
	}
}

type registerRequest struct {
	Username string `json:"username"`
	Nickname string `json:"nickname"`
	Password string `json:"password"`
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type updateProfileRequest struct {
	Nickname      *string `json:"nickname"`
	AvatarMediaID *string `json:"avatar_media_id"`
}

func (h *AuthHandler) Register(c *gin.Context) {
	var req registerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, model.ErrInvalidInput)
		return
	}

	profile, rawToken, err := h.auth.Register(c.Request.Context(), service.RegisterInput{
		Username: req.Username,
		Nickname: req.Nickname,
		Password: req.Password,
	})
	if err != nil {
		writeError(c, err)
		return
	}

	h.setSessionCookie(c, rawToken)
	c.JSON(http.StatusCreated, gin.H{"user": profile})
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, model.ErrInvalidInput)
		return
	}

	profile, rawToken, err := h.auth.Login(c.Request.Context(), service.LoginInput{
		Username: req.Username,
		Password: req.Password,
	})
	if err != nil {
		writeError(c, err)
		return
	}

	h.setSessionCookie(c, rawToken)
	c.JSON(http.StatusOK, gin.H{"user": profile})
}

func (h *AuthHandler) Logout(c *gin.Context) {
	token, _ := c.Cookie(SessionCookieName)
	if token != "" {
		if err := h.auth.Logout(c.Request.Context(), token); err != nil {
			writeError(c, err)
			return
		}
	}
	h.clearSessionCookie(c)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *AuthHandler) Me(c *gin.Context) {
	profile, err := h.auth.GetCurrentUser(c.Request.Context(), currentUserID(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"user": profile})
}

func (h *AuthHandler) UpdateProfile(c *gin.Context) {
	var req updateProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, model.ErrInvalidInput)
		return
	}

	var avatarMediaID *uint64
	if req.AvatarMediaID != nil {
		parsed, err := strconv.ParseUint(*req.AvatarMediaID, 10, 64)
		if err != nil || parsed == 0 {
			writeError(c, model.ErrInvalidInput)
			return
		}
		avatarMediaID = &parsed
	}

	profile, err := h.auth.UpdateProfile(c.Request.Context(), currentUserID(c), service.UpdateProfileInput{
		Nickname:      req.Nickname,
		AvatarMediaID: avatarMediaID,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"user": profile})
}

func (h *AuthHandler) setSessionCookie(c *gin.Context, rawToken string) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(SessionCookieName, rawToken, int(h.sessionTTL.Seconds()), "/", "", h.cookieSecure, true)
}

func (h *AuthHandler) clearSessionCookie(c *gin.Context) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(SessionCookieName, "", -1, "/", "", h.cookieSecure, true)
}
