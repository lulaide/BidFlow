package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"bidflow/internal/model"
	"github.com/gin-gonic/gin"
)

type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeError(c *gin.Context, err error) {
	status, code, msg := mapDomainError(err)
	if status >= http.StatusInternalServerError && status != http.StatusServiceUnavailable {
		slog.Error("unhandled request error",
			"path", c.FullPath(),
			"method", c.Request.Method,
			"request_id", c.GetString(ctxKeyRequestID),
			"error", err,
		)
	}
	c.JSON(status, gin.H{"error": ErrorBody{Code: code, Message: msg}})
}

func mapDomainError(err error) (status int, code string, msg string) {
	switch {
	case errors.Is(err, model.ErrInvalidInput):
		return http.StatusBadRequest, "INVALID_INPUT", err.Error()
	case errors.Is(err, model.ErrInvalidCredentials):
		return http.StatusUnauthorized, "INVALID_CREDENTIALS", "invalid username or password"
	case errors.Is(err, model.ErrUnauthorized):
		return http.StatusUnauthorized, "UNAUTHORIZED", "authentication required"
	case errors.Is(err, model.ErrSelfBidForbidden):
		return http.StatusForbidden, "SELF_BID_FORBIDDEN", err.Error()
	case errors.Is(err, model.ErrMediaNotOwned):
		return http.StatusForbidden, "MEDIA_FORBIDDEN", err.Error()
	case errors.Is(err, model.ErrForbidden):
		return http.StatusForbidden, "FORBIDDEN", "access denied"
	case errors.Is(err, model.ErrNotFound):
		return http.StatusNotFound, "NOT_FOUND", "resource not found"
	case errors.Is(err, model.ErrUsernameTaken):
		return http.StatusConflict, "USERNAME_TAKEN", "username already taken"
	case errors.Is(err, model.ErrIdempotencyConflict):
		return http.StatusConflict, "IDEMPOTENCY_CONFLICT", err.Error()
	case errors.Is(err, model.ErrAuctionNotStarted):
		return http.StatusConflict, "AUCTION_NOT_STARTED", err.Error()
	case errors.Is(err, model.ErrAuctionEnded):
		return http.StatusConflict, "AUCTION_ENDED", err.Error()
	case errors.Is(err, model.ErrAuctionNotOpen):
		return http.StatusConflict, "AUCTION_NOT_OPEN", err.Error()
	case errors.Is(err, model.ErrBidTooLow):
		return http.StatusConflict, "BID_TOO_LOW", err.Error()
	case errors.Is(err, model.ErrInsufficientFund):
		return http.StatusConflict, "INSUFFICIENT_BALANCE", "insufficient available balance"
	case errors.Is(err, model.ErrConflict):
		return http.StatusConflict, "CONFLICT", err.Error()
	case errors.Is(err, model.ErrFileTooLarge):
		return http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "uploaded file exceeds size limit"
	case errors.Is(err, model.ErrUnsupportedMediaType):
		return http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", err.Error()
	case errors.Is(err, model.ErrRateLimited):
		return http.StatusTooManyRequests, "RATE_LIMITED", err.Error()
	case errors.Is(err, model.ErrServiceDegraded):
		return http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "service temporarily unavailable, please retry"
	default:
		return http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error"
	}
}
