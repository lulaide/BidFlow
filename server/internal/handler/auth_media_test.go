package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"bidflow/internal/config"
	"bidflow/internal/handler"
	"bidflow/internal/model"
	"bidflow/internal/service"
	"bidflow/internal/store"
	"github.com/gin-gonic/gin"
)

type failingSessionStore struct{}

func (failingSessionStore) CreateSession(context.Context, uint64, time.Duration) (string, error) {
	return "", errors.New("redis connection refused")
}
func (failingSessionStore) GetSession(context.Context, string) (uint64, bool, error) {
	return 0, false, errors.New("redis connection refused")
}
func (failingSessionStore) DeleteSession(context.Context, string) error {
	return errors.New("redis connection refused")
}

func TestAuthAndMediaIntegration(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	ctx := context.Background()
	db, err := store.OpenMySQL(ctx, cfg.MySQLDSN)
	if err != nil {
		t.Skipf("mysql not reachable, skipping integration test: %v", err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })

	rdb, err := store.OpenRedis(ctx, cfg.RedisAddr, cfg.RedisPass, cfg.RedisDB)
	if err != nil {
		t.Skipf("redis not reachable, skipping integration test: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close() })

	s3Store, err := store.NewSeaweedS3Store(ctx, store.S3Config{
		Endpoint:  cfg.S3Endpoint,
		Region:    cfg.S3Region,
		Bucket:    cfg.S3Bucket,
		AccessKey: cfg.S3AccessKey,
		SecretKey: cfg.S3SecretKey,
	})
	if err != nil {
		t.Fatalf("init s3: %v", err)
	}
	if err := s3Store.EnsureBucket(ctx); err != nil {
		t.Skipf("seaweedfs not reachable, skipping integration test: %v", err)
	}

	userStore := store.NewUserStore(db)
	sessionStore := store.NewRedisSessionStore(rdb)
	authSvc := service.NewAuthService(userStore, sessionStore, time.Hour, 1000000)
	mediaSvc := service.NewMediaService(userStore, s3Store)

	// Two independent Gin router instances sharing the same Redis & MySQL (simulating API A & API B).
	routerA := handler.NewRouter(handler.RouterDeps{
		InstanceID:     "api-a",
		AllowedOrigins: []string{"http://localhost:8080"},
		SessionTTL:     time.Hour,
		Sessions:       sessionStore,
		AuthService:    authSvc,
		MediaService:   mediaSvc,
	})
	routerB := handler.NewRouter(handler.RouterDeps{
		InstanceID:     "api-b",
		AllowedOrigins: []string{"http://localhost:8080"},
		SessionTTL:     time.Hour,
		Sessions:       sessionStore,
		AuthService:    authSvc,
		MediaService:   mediaSvc,
	})

	suffix := time.Now().UTC().Format("150405.000")
	user1Name := "u1_" + sanitizeSuffix(suffix)
	user2Name := "u2_" + sanitizeSuffix(suffix)
	var uploadedKeys []string

	t.Cleanup(func() {
		for _, k := range uploadedKeys {
			_ = s3Store.DeleteObject(context.Background(), k)
		}
		var users []model.User
		if err := db.Where("username IN ?", []string{user1Name, user2Name}).Find(&users).Error; err == nil && len(users) > 0 {
			ids := make([]uint64, 0, len(users))
			for _, u := range users {
				ids = append(ids, u.ID)
			}
			_ = db.Model(&model.User{}).Where("id IN ?", ids).Update("avatar_media_id", nil).Error
			_ = db.Where("owner_user_id IN ?", ids).Delete(&model.MediaObject{}).Error
			_ = db.Where("user_id IN ?", ids).Delete(&model.WalletLedger{}).Error
			_ = db.Where("user_id IN ?", ids).Delete(&model.Wallet{}).Error
			_ = db.Where("id IN ?", ids).Delete(&model.User{}).Error
		}
	})

	// 1. Register user 1 on API A
	regResp := doJSON(routerA, http.MethodPost, "/api/auth/register", map[string]any{
		"username": user1Name,
		"nickname": "Alice",
		"password": "password123",
	}, nil, "http://localhost:8080")
	if regResp.Code != http.StatusCreated {
		t.Fatalf("expected 201 on register, got %d: %s", regResp.Code, regResp.Body.String())
	}
	cookie1 := findCookie(regResp.Result().Cookies(), handler.SessionCookieName)
	if cookie1 == nil || !cookie1.HttpOnly || cookie1.SameSite != http.SameSiteLaxMode {
		t.Fatalf("expected HttpOnly SameSite=Lax session cookie, got %+v", cookie1)
	}

	var regBody struct {
		User model.UserProfile `json:"user"`
	}
	mustDecode(t, regResp.Body.Bytes(), &regBody)
	if regBody.User.AvailableBalance != 1000000 || regBody.User.FrozenBalance != 0 {
		t.Fatalf("unexpected initial wallet balance: %+v", regBody.User)
	}

	// 2. Duplicate registration returns 409
	dupResp := doJSON(routerA, http.MethodPost, "/api/auth/register", map[string]any{
		"username": user1Name,
		"nickname": "Alice2",
		"password": "password123",
	}, nil, "http://localhost:8080")
	if dupResp.Code != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate username, got %d", dupResp.Code)
	}

	// 3. Cross-instance session check: cookie issued by API A works on API B
	meB := doJSON(routerB, http.MethodGet, "/api/auth/me", nil, cookie1, "")
	if meB.Code != http.StatusOK {
		t.Fatalf("expected 200 on api-b /api/auth/me, got %d: %s", meB.Code, meB.Body.String())
	}

	// 4. CSRF check rejects untrusted Origin
	csrfResp := doJSON(routerA, http.MethodPost, "/api/auth/logout", nil, cookie1, "https://evil.example")
	if csrfResp.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-origin write, got %d", csrfResp.Code)
	}

	// 5. Spoofed image (HTML masquerading as .jpg) rejected with 415
	spoofResp := doMultipartUpload(t, routerA, "/api/media/upload", "AVATAR", "evil.jpg", []byte("<script>alert(1)</script>"), cookie1)
	if spoofResp.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for spoofed image, got %d: %s", spoofResp.Code, spoofResp.Body.String())
	}

	// 6. Valid PNG avatar upload succeeds and is persisted to SeaweedFS S3
	pngBytes := makeTestPNG(t)
	upResp := doMultipartUpload(t, routerA, "/api/media/upload", "AVATAR", "avatar.png", pngBytes, cookie1)
	if upResp.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid png upload, got %d: %s", upResp.Code, upResp.Body.String())
	}
	var upBody struct {
		Media model.MediaUploadResult `json:"media"`
	}
	mustDecode(t, upResp.Body.Bytes(), &upBody)
	uploadedKeys = append(uploadedKeys, upBody.Media.ObjectKey)

	// Verify anonymous read from SeaweedFS S3 works (same path Nginx proxies for /media/)
	s3Resp, err := http.Get(cfg.S3Endpoint + "/" + cfg.S3Bucket + "/" + upBody.Media.ObjectKey)
	if err != nil {
		t.Fatalf("fetch uploaded media from seaweedfs: %v", err)
	}
	defer s3Resp.Body.Close()
	if s3Resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 reading uploaded media from seaweedfs, got %d", s3Resp.StatusCode)
	}
	fetchedBytes, _ := io.ReadAll(s3Resp.Body)
	if !bytes.Equal(fetchedBytes, pngBytes) {
		t.Fatalf("downloaded bytes from seaweedfs differ from uploaded png")
	}

	// 7. IDOR check: user 2 cannot attach user 1's avatar_media_id
	reg2Resp := doJSON(routerB, http.MethodPost, "/api/auth/register", map[string]any{
		"username": user2Name,
		"nickname": "Bob",
		"password": "password123",
	}, nil, "http://localhost:8080")
	if reg2Resp.Code != http.StatusCreated {
		t.Fatalf("expected 201 on user2 register, got %d", reg2Resp.Code)
	}
	cookie2 := findCookie(reg2Resp.Result().Cookies(), handler.SessionCookieName)

	idorResp := doJSON(routerB, http.MethodPatch, "/api/profile", map[string]any{
		"avatar_media_id": upBody.Media.ID,
	}, cookie2, "http://localhost:8080")
	if idorResp.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-user media attachment, got %d: %s", idorResp.Code, idorResp.Body.String())
	}

	// 8. User 1 attaches own avatar & updates nickname
	patchResp := doJSON(routerA, http.MethodPatch, "/api/profile", map[string]any{
		"nickname":        "Alice Pro",
		"avatar_media_id": upBody.Media.ID,
	}, cookie1, "http://localhost:8080")
	if patchResp.Code != http.StatusOK {
		t.Fatalf("expected 200 on profile update, got %d: %s", patchResp.Code, patchResp.Body.String())
	}
	var patchBody struct {
		User model.UserProfile `json:"user"`
	}
	mustDecode(t, patchResp.Body.Bytes(), &patchBody)
	if patchBody.User.Nickname != "Alice Pro" || patchBody.User.AvatarURL == nil || *patchBody.User.AvatarURL != upBody.Media.URL {
		t.Fatalf("unexpected updated profile: %+v", patchBody.User)
	}

	// 9. Logout on API B revokes session on API A immediately
	logoutResp := doJSON(routerB, http.MethodPost, "/api/auth/logout", nil, cookie1, "http://localhost:8080")
	if logoutResp.Code != http.StatusOK {
		t.Fatalf("expected 200 on logout, got %d", logoutResp.Code)
	}
	meAfterLogout := doJSON(routerA, http.MethodGet, "/api/auth/me", nil, cookie1, "")
	if meAfterLogout.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after cross-instance logout, got %d", meAfterLogout.Code)
	}

	// 10. Login with wrong password returns 401, correct password returns 200
	badLogin := doJSON(routerA, http.MethodPost, "/api/auth/login", map[string]any{
		"username": user1Name,
		"password": "wrongpassword",
	}, nil, "http://localhost:8080")
	if badLogin.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong password, got %d", badLogin.Code)
	}
	goodLogin := doJSON(routerA, http.MethodPost, "/api/auth/login", map[string]any{
		"username": user1Name,
		"password": "password123",
	}, nil, "http://localhost:8080")
	if goodLogin.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid login, got %d: %s", goodLogin.Code, goodLogin.Body.String())
	}

	// 11. Redis outage degradation: protected /api/auth/me returns 503, public /api/health returns 200
	degradedRouter := handler.NewRouter(handler.RouterDeps{
		InstanceID:     "api-degraded",
		AllowedOrigins: []string{"http://localhost:8080"},
		SessionTTL:     time.Hour,
		Sessions:       failingSessionStore{},
		AuthService:    service.NewAuthService(userStore, failingSessionStore{}, time.Hour, 1000000),
		MediaService:   mediaSvc,
	})
	degradedMe := doJSON(degradedRouter, http.MethodGet, "/api/auth/me", nil, cookie2, "")
	if degradedMe.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when redis session fails, got %d", degradedMe.Code)
	}
	degradedHealth := doJSON(degradedRouter, http.MethodGet, "/api/health", nil, cookie2, "")
	if degradedHealth.Code != http.StatusOK {
		t.Fatalf("expected 200 on public route during redis session outage, got %d", degradedHealth.Code)
	}
}

func doJSON(r http.Handler, method, path string, body any, cookie *http.Cookie, origin string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func doMultipartUpload(t *testing.T, r http.Handler, path, purpose, filename string, content []byte, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("purpose", purpose)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	_, _ = fw.Write(content)
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", "http://localhost:8080")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func findCookie(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func makeTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 246, G: 130, B: 31, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func mustDecode(t *testing.T, raw []byte, dst any) {
	t.Helper()
	if err := json.Unmarshal(raw, dst); err != nil {
		t.Fatalf("decode json %s: %v", string(raw), err)
	}
}

func sanitizeSuffix(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			out = append(out, s[i])
		}
	}
	return string(out)
}
