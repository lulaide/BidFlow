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
	ErrFileTooLarge         = errors.New("file too large")
	ErrUnsupportedMediaType = errors.New("unsupported media type")
	ErrMediaNotOwned        = errors.New("media object does not belong to current user or has invalid purpose")
	ErrServiceDegraded      = errors.New("dependency temporarily unavailable")
)
