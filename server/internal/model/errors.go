package model

import "errors"

var (
	ErrUnauthorized     = errors.New("unauthorized")
	ErrForbidden        = errors.New("forbidden")
	ErrNotFound         = errors.New("not found")
	ErrConflict         = errors.New("conflict")
	ErrInvalidInput     = errors.New("invalid input")
	ErrInsufficientFund = errors.New("insufficient available balance")
	ErrServiceDegraded  = errors.New("dependency temporarily unavailable")
)
