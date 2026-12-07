package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"bidflow/internal/model"
	"bidflow/internal/store"
	"github.com/oklog/ulid/v2"
	"golang.org/x/crypto/bcrypt"
)

var (
	usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_]{3,32}$`)
	// dummyBcryptHash is used when a username is not found to keep login timing consistent.
	dummyBcryptHash, _ = bcrypt.GenerateFromPassword([]byte("bidflow-dummy-password-placeholder"), bcrypt.DefaultCost)
)

type AuthService struct {
	users             *store.UserStore
	sessions          store.SessionStore
	sessionTTL        time.Duration
	initialBalanceFen int64
}

func NewAuthService(
	users *store.UserStore,
	sessions store.SessionStore,
	sessionTTL time.Duration,
	initialBalanceFen int64,
) *AuthService {
	return &AuthService{
		users:             users,
		sessions:          sessions,
		sessionTTL:        sessionTTL,
		initialBalanceFen: initialBalanceFen,
	}
}

type RegisterInput struct {
	Username string
	Nickname string
	Password string
}

type LoginInput struct {
	Username string
	Password string
}

type UpdateProfileInput struct {
	Nickname      *string
	AvatarMediaID *uint64
}

func (s *AuthService) Register(ctx context.Context, in RegisterInput) (*model.UserProfile, string, error) {
	username := strings.TrimSpace(in.Username)
	nickname := strings.TrimSpace(in.Nickname)
	if !usernamePattern.MatchString(username) {
		return nil, "", fmt.Errorf("%w: username must be 3-32 letters, digits, or underscores", model.ErrInvalidInput)
	}
	if len([]rune(nickname)) < 1 || len([]rune(nickname)) > 32 {
		return nil, "", fmt.Errorf("%w: nickname must be 1-32 characters", model.ErrInvalidInput)
	}
	if len(in.Password) < 8 || len(in.Password) > 72 {
		return nil, "", fmt.Errorf("%w: password must be 8-72 characters", model.ErrInvalidInput)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, "", fmt.Errorf("hash password: %w", err)
	}

	publicID, err := newULID()
	if err != nil {
		return nil, "", err
	}

	user := &model.User{
		PublicID:     publicID,
		Username:     username,
		Nickname:     nickname,
		PasswordHash: string(hash),
	}

	wallet, err := s.users.CreateUserWithWallet(ctx, user, s.initialBalanceFen)
	if err != nil {
		return nil, "", err
	}

	rawToken, err := s.sessions.CreateSession(ctx, user.ID, s.sessionTTL)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", model.ErrServiceDegraded, err)
	}

	return buildUserProfile(user, wallet, nil), rawToken, nil
}

func (s *AuthService) Login(ctx context.Context, in LoginInput) (*model.UserProfile, string, error) {
	username := strings.TrimSpace(in.Username)
	if username == "" || in.Password == "" {
		return nil, "", model.ErrInvalidCredentials
	}

	user, err := s.users.GetUserByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			_ = bcrypt.CompareHashAndPassword(dummyBcryptHash, []byte(in.Password))
			return nil, "", model.ErrInvalidCredentials
		}
		return nil, "", err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(in.Password)); err != nil {
		return nil, "", model.ErrInvalidCredentials
	}

	rawToken, err := s.sessions.CreateSession(ctx, user.ID, s.sessionTTL)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", model.ErrServiceDegraded, err)
	}

	u, wallet, avatar, err := s.users.GetUserWithWallet(ctx, user.ID)
	if err != nil {
		return nil, "", err
	}

	return buildUserProfile(u, wallet, avatar), rawToken, nil
}

func (s *AuthService) Logout(ctx context.Context, rawToken string) error {
	if err := s.sessions.DeleteSession(ctx, rawToken); err != nil {
		return fmt.Errorf("%w: %v", model.ErrServiceDegraded, err)
	}
	return nil
}

func (s *AuthService) GetCurrentUser(ctx context.Context, userID uint64) (*model.UserProfile, error) {
	user, wallet, avatar, err := s.users.GetUserWithWallet(ctx, userID)
	if err != nil {
		return nil, err
	}
	return buildUserProfile(user, wallet, avatar), nil
}

func (s *AuthService) UpdateProfile(ctx context.Context, userID uint64, in UpdateProfileInput) (*model.UserProfile, error) {
	var cleanNickname *string
	if in.Nickname != nil {
		trimmed := strings.TrimSpace(*in.Nickname)
		if len([]rune(trimmed)) < 1 || len([]rune(trimmed)) > 32 {
			return nil, fmt.Errorf("%w: nickname must be 1-32 characters", model.ErrInvalidInput)
		}
		cleanNickname = &trimmed
	}

	if cleanNickname == nil && in.AvatarMediaID == nil {
		return nil, fmt.Errorf("%w: nothing to update", model.ErrInvalidInput)
	}

	if err := s.users.UpdateProfile(ctx, userID, cleanNickname, in.AvatarMediaID); err != nil {
		return nil, err
	}
	return s.GetCurrentUser(ctx, userID)
}

func buildUserProfile(user *model.User, wallet *model.Wallet, avatar *model.MediaObject) *model.UserProfile {
	var avatarMediaID *string
	if user.AvatarMediaID != nil {
		v := strconv.FormatUint(*user.AvatarMediaID, 10)
		avatarMediaID = &v
	}

	var avatarURL *string
	if avatar != nil {
		url := "/media/" + avatar.ObjectKey
		avatarURL = &url
	}

	return &model.UserProfile{
		ID:               strconv.FormatUint(user.ID, 10),
		PublicID:         user.PublicID,
		Username:         user.Username,
		Nickname:         user.Nickname,
		AvatarMediaID:    avatarMediaID,
		AvatarURL:        avatarURL,
		AvailableBalance: wallet.AvailableBalance,
		FrozenBalance:    wallet.FrozenBalance,
		CreatedAt:        user.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func newULID() (string, error) {
	id, err := ulid.New(ulid.Timestamp(time.Now().UTC()), rand.Reader)
	if err != nil {
		return "", fmt.Errorf("generate ulid: %w", err)
	}
	return id.String(), nil
}
