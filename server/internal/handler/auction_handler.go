package handler

import (
	"net/http"
	"strconv"
	"time"

	"bidflow/internal/model"
	"bidflow/internal/service"
	"bidflow/internal/store"
	"github.com/gin-gonic/gin"
)

type AuctionHandler struct {
	auctions *service.AuctionService
	bids     *service.BidService
}

func NewAuctionHandler(auctions *service.AuctionService, bids *service.BidService) *AuctionHandler {
	return &AuctionHandler{
		auctions: auctions,
		bids:     bids,
	}
}

type createAuctionRequest struct {
	Title           string  `json:"title"`
	Description     string  `json:"description"`
	CoverMediaID    *string `json:"cover_media_id"`
	StartPrice      int64   `json:"start_price"`
	MinIncrement    int64   `json:"min_increment"`
	StartsAt        *string `json:"starts_at"`
	EndAt           string  `json:"end_at"`
	EnableAntiSnipe *bool   `json:"enable_anti_snipe"`
	MaxExtendSec    int64   `json:"max_extend_seconds"`
}

type placeBidRequest struct {
	Amount    int64  `json:"amount"`
	RequestID string `json:"request_id"`
}

func (h *AuctionHandler) Create(c *gin.Context) {
	var req createAuctionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, model.ErrInvalidInput)
		return
	}

	var coverMediaID *uint64
	if req.CoverMediaID != nil && *req.CoverMediaID != "" {
		parsed, err := service.ParseUint64ID(*req.CoverMediaID)
		if err != nil {
			writeError(c, err)
			return
		}
		coverMediaID = &parsed
	}

	var startsAt *time.Time
	if req.StartsAt != nil && *req.StartsAt != "" {
		parsed, err := time.Parse(time.RFC3339, *req.StartsAt)
		if err != nil {
			writeError(c, model.ErrInvalidInput)
			return
		}
		startsAt = &parsed
	}

	endAt, err := time.Parse(time.RFC3339, req.EndAt)
	if err != nil {
		writeError(c, model.ErrInvalidInput)
		return
	}

	enableAntiSnipe := true
	if req.EnableAntiSnipe != nil {
		enableAntiSnipe = *req.EnableAntiSnipe
	}

	snap, err := h.auctions.CreateAuction(c.Request.Context(), currentUserID(c), service.CreateAuctionInput{
		Title:           req.Title,
		Description:     req.Description,
		CoverMediaID:    coverMediaID,
		StartPrice:      req.StartPrice,
		MinIncrement:    req.MinIncrement,
		StartsAt:        startsAt,
		EndAt:           endAt,
		EnableAntiSnipe: enableAntiSnipe,
		MaxExtendSec:    req.MaxExtendSec,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, snap)
}

func (h *AuctionHandler) List(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	items, total, now, err := h.auctions.ListAuctions(c.Request.Context(), store.ListAuctionsFilter{
		Status:   c.DefaultQuery("status", "ALL"),
		Query:    c.Query("q"),
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"items":      items,
		"total":      total,
		"page":       max(page, 1),
		"page_size":  clampPageSize(pageSize),
		"server_now": now.Format(time.RFC3339Nano),
	})
}

func (h *AuctionHandler) Hot(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	items, now, source, err := h.auctions.GetHotAuctions(c.Request.Context(), limit)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"items":      items,
		"source":     source,
		"server_now": now.Format(time.RFC3339Nano),
	})
}

func (h *AuctionHandler) Detail(c *gin.Context) {
	auctionID, err := h.auctions.ResolvePublicID(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeError(c, err)
		return
	}
	snap, err := h.auctions.GetDetail(c.Request.Context(), auctionID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, snap)
}

func (h *AuctionHandler) PriceCurve(c *gin.Context) {
	auctionID, err := h.auctions.ResolvePublicID(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeError(c, err)
		return
	}
	var throughSeq uint64
	if raw := c.Query("through"); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			writeError(c, model.ErrInvalidInput)
			return
		}
		throughSeq = parsed
	}
	points, err := h.auctions.GetPriceCurve(c.Request.Context(), auctionID, throughSeq)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"points": points})
}

func (h *AuctionHandler) PlaceBid(c *gin.Context) {
	auctionID, err := h.auctions.ResolvePublicID(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeError(c, err)
		return
	}
	var req placeBidRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, model.ErrInvalidInput)
		return
	}
	res, err := h.bids.PlaceBid(c.Request.Context(), service.PlaceBidInput{
		AuctionID: auctionID,
		BidderID:  currentUserID(c),
		Amount:    req.Amount,
		RequestID: req.RequestID,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	status := http.StatusCreated
	if res.Idempotent {
		status = http.StatusOK
	}
	c.JSON(status, res)
}

func (h *AuctionHandler) MyAuctions(c *gin.Context) {
	items, err := h.auctions.ListMyAuctions(c.Request.Context(), currentUserID(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *AuctionHandler) MyBids(c *gin.Context) {
	items, err := h.auctions.ListMyBids(c.Request.Context(), currentUserID(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *AuctionHandler) MyOrders(c *gin.Context) {
	items, err := h.auctions.ListMyOrders(c.Request.Context(), currentUserID(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func clampPageSize(ps int) int {
	if ps <= 0 {
		return 20
	}
	if ps > 50 {
		return 50
	}
	return ps
}
