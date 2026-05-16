package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"gonotify/internal/domain"
	"gonotify/internal/repository"
)

var ErrAppNotFound = errors.New("app not found")
var ErrAppDisabled = errors.New("app disabled")
var ErrAppKeyNotFound = errors.New("app key not found")
var ErrAppKeyDisabled = errors.New("app key disabled")
var ErrInvalidAppInput = errors.New("invalid app input")

type TokenGenerator func() (string, error)

type AppService struct {
	repo        repository.AppRepository
	appIDGen    IDGenerator
	appKeyIDGen IDGenerator
	tokenGen    TokenGenerator
	now         func() time.Time
}

type CreateAppInput struct {
	Name string
}

type CreateAppKeyInput struct {
	AppID string
	Name  string
}

type AppKeyWithToken struct {
	Key   domain.AppKey `json:"key"`
	Token string        `json:"token"`
}

func NewAppService(repo repository.AppRepository) *AppService {
	return &AppService{
		repo:        repo,
		appIDGen:    NewRandomIDGenerator("app"),
		appKeyIDGen: NewRandomIDGenerator("key"),
		tokenGen:    NewAppKeyTokenE,
		now:         time.Now().UTC,
	}
}

func (s *AppService) WithGenerators(appIDGen, appKeyIDGen IDGenerator, tokenGen TokenGenerator) *AppService {
	if appIDGen != nil {
		s.appIDGen = appIDGen
	}
	if appKeyIDGen != nil {
		s.appKeyIDGen = appKeyIDGen
	}
	if tokenGen != nil {
		s.tokenGen = tokenGen
	}
	return s
}

func (s *AppService) CreateApp(ctx context.Context, input CreateAppInput) (domain.App, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return domain.App{}, ErrInvalidAppInput
	}
	appID, err := s.appIDGen()
	if err != nil {
		return domain.App{}, err
	}
	now := s.now()
	app := domain.App{ID: appID, Name: name, Status: domain.AppStatusActive, CreatedAt: now, UpdatedAt: now}
	if err := s.repo.CreateApp(ctx, app); err != nil {
		return domain.App{}, err
	}
	return app, nil
}

func (s *AppService) ListApps(ctx context.Context, limit int) ([]domain.App, error) {
	return s.repo.ListApps(ctx, limit)
}

func (s *AppService) GetApp(ctx context.Context, id string) (domain.App, error) {
	app, err := s.repo.GetApp(ctx, strings.TrimSpace(id))
	if err != nil {
		if errors.Is(err, repository.ErrAppNotFound) {
			return domain.App{}, ErrAppNotFound
		}
		return domain.App{}, err
	}
	return app, nil
}

func (s *AppService) DisableApp(ctx context.Context, id string) (domain.App, error) {
	app, err := s.repo.SetAppStatus(ctx, strings.TrimSpace(id), domain.AppStatusDisabled, s.now())
	return mapAppRepoError(app, err)
}

func (s *AppService) EnableApp(ctx context.Context, id string) (domain.App, error) {
	app, err := s.repo.SetAppStatus(ctx, strings.TrimSpace(id), domain.AppStatusActive, s.now())
	return mapAppRepoError(app, err)
}

func (s *AppService) PauseAppDelivery(ctx context.Context, id string) (domain.App, error) {
	app, err := s.repo.SetAppStatus(ctx, strings.TrimSpace(id), domain.AppStatusPaused, s.now())
	return mapAppRepoError(app, err)
}

func (s *AppService) ResumeAppDelivery(ctx context.Context, id string) (domain.App, error) {
	app, err := s.repo.SetAppStatus(ctx, strings.TrimSpace(id), domain.AppStatusActive, s.now())
	return mapAppRepoError(app, err)
}

func (s *AppService) CreateAppKey(ctx context.Context, input CreateAppKeyInput) (AppKeyWithToken, error) {
	app, err := s.GetApp(ctx, input.AppID)
	if err != nil {
		return AppKeyWithToken{}, err
	}
	if app.Status == domain.AppStatusDisabled {
		return AppKeyWithToken{}, ErrAppDisabled
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = "default"
	}
	token, err := s.tokenGen()
	if err != nil {
		return AppKeyWithToken{}, err
	}
	keyID, err := s.appKeyIDGen()
	if err != nil {
		return AppKeyWithToken{}, err
	}
	now := s.now()
	key := domain.AppKey{
		ID:          keyID,
		AppID:       app.ID,
		Name:        name,
		TokenHash:   HashAppKeyToken(token),
		TokenPrefix: appKeyPrefix(token),
		Status:      domain.AppKeyStatusActive,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.repo.CreateAppKey(ctx, key); err != nil {
		return AppKeyWithToken{}, err
	}
	return AppKeyWithToken{Key: key, Token: token}, nil
}

func (s *AppService) RotateAppKey(ctx context.Context, input CreateAppKeyInput) (AppKeyWithToken, error) {
	app, err := s.GetApp(ctx, input.AppID)
	if err != nil {
		return AppKeyWithToken{}, err
	}
	if app.Status == domain.AppStatusDisabled {
		return AppKeyWithToken{}, ErrAppDisabled
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = "default"
	}
	token, err := s.tokenGen()
	if err != nil {
		return AppKeyWithToken{}, err
	}
	keyID, err := s.appKeyIDGen()
	if err != nil {
		return AppKeyWithToken{}, err
	}
	now := s.now()
	key := domain.AppKey{
		ID:          keyID,
		AppID:       app.ID,
		Name:        name,
		TokenHash:   HashAppKeyToken(token),
		TokenPrefix: appKeyPrefix(token),
		Status:      domain.AppKeyStatusActive,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.repo.RotateAppKey(ctx, key, now); err != nil {
		return AppKeyWithToken{}, err
	}
	return AppKeyWithToken{Key: key, Token: token}, nil
}

func (s *AppService) ListAppKeys(ctx context.Context, appID string) ([]domain.AppKey, error) {
	appID = strings.TrimSpace(appID)
	if _, err := s.GetApp(ctx, appID); err != nil {
		return nil, err
	}
	keys, err := s.repo.ListAppKeys(ctx, appID)
	if err != nil {
		if errors.Is(err, repository.ErrAppNotFound) {
			return nil, ErrAppNotFound
		}
		return nil, err
	}
	return keys, nil
}

func (s *AppService) DisableAppKey(ctx context.Context, appID, keyID string) (domain.AppKey, error) {
	keys, err := s.ListAppKeys(ctx, appID)
	if err != nil {
		return domain.AppKey{}, err
	}
	found := false
	for _, key := range keys {
		if key.ID == keyID {
			found = true
			break
		}
	}
	if !found {
		return domain.AppKey{}, ErrAppKeyNotFound
	}
	key, err := s.repo.DisableAppKey(ctx, strings.TrimSpace(keyID), s.now())
	return mapAppKeyRepoError(key, err)
}

func (s *AppService) AuthenticateAppKey(ctx context.Context, token string) (domain.App, domain.AppKey, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return domain.App{}, domain.AppKey{}, ErrAppKeyNotFound
	}
	key, err := s.repo.GetAppKeyByHash(ctx, HashAppKeyToken(token))
	if err != nil {
		if errors.Is(err, repository.ErrAppKeyNotFound) {
			return domain.App{}, domain.AppKey{}, ErrAppKeyNotFound
		}
		return domain.App{}, domain.AppKey{}, err
	}
	if key.Status == domain.AppKeyStatusDisabled {
		return domain.App{}, domain.AppKey{}, ErrAppKeyDisabled
	}
	app, err := s.GetApp(ctx, key.AppID)
	if err != nil {
		return domain.App{}, domain.AppKey{}, err
	}
	if app.Status == domain.AppStatusDisabled {
		return domain.App{}, domain.AppKey{}, ErrAppDisabled
	}
	_ = s.repo.TouchAppKey(ctx, key.ID, s.now())
	return app, key, nil
}

func NewAppKeyTokenE() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "gnk_" + hex.EncodeToString(buf), nil
}

func HashAppKeyToken(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}

func appKeyPrefix(token string) string {
	token = strings.TrimSpace(token)
	if len(token) <= 12 {
		return token
	}
	return token[:12]
}

func mapAppRepoError(app domain.App, err error) (domain.App, error) {
	if err == nil {
		return app, nil
	}
	if errors.Is(err, repository.ErrAppNotFound) {
		return domain.App{}, ErrAppNotFound
	}
	return domain.App{}, err
}

func mapAppKeyRepoError(key domain.AppKey, err error) (domain.AppKey, error) {
	if err == nil {
		return key, nil
	}
	if errors.Is(err, repository.ErrAppKeyNotFound) {
		return domain.AppKey{}, ErrAppKeyNotFound
	}
	return domain.AppKey{}, err
}
