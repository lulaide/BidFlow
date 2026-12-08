package handler

import (
	"net/http"

	"bidflow/internal/model"
	"bidflow/internal/service"
	"github.com/gin-gonic/gin"
)

type WalletHandler struct {
	wallets *service.WalletService
}

func NewWalletHandler(wallets *service.WalletService) *WalletHandler {
	return &WalletHandler{wallets: wallets}
}

type topUpRequest struct {
	Amount int64 `json:"amount"`
}

func (h *WalletHandler) Overview(c *gin.Context) {
	overview, err := h.wallets.GetOverview(c.Request.Context(), currentUserID(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, overview)
}

func (h *WalletHandler) TopUp(c *gin.Context) {
	var req topUpRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, model.ErrInvalidInput)
		return
	}
	overview, err := h.wallets.TopUp(c.Request.Context(), currentUserID(c), req.Amount)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, overview)
}
