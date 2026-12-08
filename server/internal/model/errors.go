package model

import "errors"

var (
	ErrUnauthorized         = errors.New("unauthorized")
	ErrInvalidCredentials   = errors.New("invalid username or password")
	ErrForbidden            = errors.New("forbidden")
	ErrNotFound             = errors.New("not found")
	ErrConflict             = errors.New("conflict")
	ErrUsernameTaken        = errors.New("username already taken")
	ErrInvalidInput         = errors.New("invalid input")
	ErrInsufficientFund     = errors.New("insufficient available balance")
	ErrSelfBidForbidden     = errors.New("seller cannot bid on own auction")
	ErrAuctionNotOpen       = errors.New("auction is not open for bidding")
	ErrAuctionNotStarted    = errors.New("auction has not started yet")
	ErrAuctionEnded         = errors.New("auction has already ended")
	ErrBidTooLow            = errors.New("bid amount is below minimum required price")
	ErrIdempotencyConflict  = errors.New("request_id already used with a different bid amount")
	ErrRateLimited          = errors.New("too many requests, please slow down")
	ErrFileTooLarge         = errors.New("file too large")
	ErrUnsupportedMediaType = errors.New("unsupported media type")
	ErrMediaNotOwned        = errors.New("media object does not belong to current user or has invalid purpose")
	ErrServiceDegraded      = errors.New("dependency temporarily unavailable")
)
