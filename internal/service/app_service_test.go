package service

import (
	"context"
	"errors"
	"testing"

	"gonotify/internal/domain"
	"gonotify/internal/repository"
)

func TestAppServiceCreatesAuthenticatesAndDisablesAppKey(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	svc := NewAppService(repo).WithGenerators(StaticIDGenerator("app_service"), StaticIDGenerator("key_service"), func() (string, error) { return "gnk_service_token", nil })
	ctx := context.Background()

	app, err := svc.CreateApp(ctx, CreateAppInput{Name: "Service App"})
	if err != nil {
		t.Fatalf("CreateApp() error = %v", err)
	}
	if app.ID != "app_service" || app.Status != domain.AppStatusActive {
		t.Fatalf("unexpected app %#v", app)
	}
	createdKey, err := svc.CreateAppKey(ctx, CreateAppKeyInput{AppID: app.ID, Name: "primary"})
	if err != nil {
		t.Fatalf("CreateAppKey() error = %v", err)
	}
	if createdKey.Token != "gnk_service_token" {
		t.Fatalf("expected one-time token in create response, got %q", createdKey.Token)
	}
	if createdKey.Key.TokenHash == createdKey.Token || createdKey.Key.TokenHash == "" {
		t.Fatalf("expected only hashed token at rest, key=%#v", createdKey.Key)
	}
	authApp, authKey, err := svc.AuthenticateAppKey(ctx, createdKey.Token)
	if err != nil {
		t.Fatalf("AuthenticateAppKey() error = %v", err)
	}
	if authApp.ID != app.ID || authKey.ID != createdKey.Key.ID {
		t.Fatalf("unexpected auth result app=%#v key=%#v", authApp, authKey)
	}
	if _, err := svc.DisableAppKey(ctx, app.ID, createdKey.Key.ID); err != nil {
		t.Fatalf("DisableAppKey() error = %v", err)
	}
	_, _, err = svc.AuthenticateAppKey(ctx, createdKey.Token)
	if !errors.Is(err, ErrAppKeyDisabled) {
		t.Fatalf("expected disabled key error, got %v", err)
	}
}

func TestAppServiceRotateDisablesOldKeys(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	tokens := []string{"gnk_old_token", "gnk_new_token"}
	nextToken := func() (string, error) {
		value := tokens[0]
		tokens = tokens[1:]
		return value, nil
	}
	svc := NewAppService(repo).WithGenerators(StaticIDGenerator("app_rotate"), SequenceIDGenerator("key_old", "key_new"), nextToken)
	ctx := context.Background()
	app, err := svc.CreateApp(ctx, CreateAppInput{Name: "Rotate App"})
	if err != nil {
		t.Fatalf("CreateApp() error = %v", err)
	}
	oldKey, err := svc.CreateAppKey(ctx, CreateAppKeyInput{AppID: app.ID, Name: "old"})
	if err != nil {
		t.Fatalf("CreateAppKey() error = %v", err)
	}
	newKey, err := svc.RotateAppKey(ctx, CreateAppKeyInput{AppID: app.ID, Name: "new"})
	if err != nil {
		t.Fatalf("RotateAppKey() error = %v", err)
	}
	if newKey.Key.ID != "key_new" || newKey.Token != "gnk_new_token" {
		t.Fatalf("unexpected rotated key %#v", newKey)
	}
	_, _, err = svc.AuthenticateAppKey(ctx, oldKey.Token)
	if !errors.Is(err, ErrAppKeyDisabled) {
		t.Fatalf("expected old key disabled after rotate, got %v", err)
	}
	if _, _, err := svc.AuthenticateAppKey(ctx, newKey.Token); err != nil {
		t.Fatalf("expected rotated key to authenticate, got %v", err)
	}
}

func TestAppServiceRotateKeepsOldKeyWhenReplacementGenerationFails(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	tokens := []string{"gnk_old_token"}
	tokenGen := func() (string, error) {
		if len(tokens) == 0 {
			return "", errGeneratorFailed
		}
		value := tokens[0]
		tokens = tokens[1:]
		return value, nil
	}
	svc := NewAppService(repo).WithGenerators(StaticIDGenerator("app_rotate_failure"), SequenceIDGenerator("key_old", "key_new"), tokenGen)
	ctx := context.Background()
	app, err := svc.CreateApp(ctx, CreateAppInput{Name: "Rotate Failure App"})
	if err != nil {
		t.Fatalf("CreateApp() error = %v", err)
	}
	oldKey, err := svc.CreateAppKey(ctx, CreateAppKeyInput{AppID: app.ID, Name: "old"})
	if err != nil {
		t.Fatalf("CreateAppKey() error = %v", err)
	}
	if _, err := svc.RotateAppKey(ctx, CreateAppKeyInput{AppID: app.ID, Name: "new"}); !errors.Is(err, errGeneratorFailed) {
		t.Fatalf("expected replacement generation failure, got %v", err)
	}
	if _, _, err := svc.AuthenticateAppKey(ctx, oldKey.Token); err != nil {
		t.Fatalf("old key should remain active when rotation replacement fails, got %v", err)
	}
}

func TestAppServiceCreateAppKeyReturnsTokenGeneratorError(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	svc := NewAppService(repo).WithGenerators(StaticIDGenerator("app_token_failure"), StaticIDGenerator("key_token_failure"), func() (string, error) {
		return "", errGeneratorFailed
	})
	ctx := context.Background()
	app, err := svc.CreateApp(ctx, CreateAppInput{Name: "Token Failure App"})
	if err != nil {
		t.Fatalf("CreateApp() error = %v", err)
	}
	if _, err := svc.CreateAppKey(ctx, CreateAppKeyInput{AppID: app.ID, Name: "primary"}); !errors.Is(err, errGeneratorFailed) {
		t.Fatalf("expected token generator error, got %v", err)
	}
}

func TestAppServiceDisabledAppRejectsNewKeysAndAuthentication(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	svc := NewAppService(repo).WithGenerators(StaticIDGenerator("app_disabled"), StaticIDGenerator("key_disabled"), func() (string, error) { return "gnk_disabled_token", nil })
	ctx := context.Background()
	app, err := svc.CreateApp(ctx, CreateAppInput{Name: "Disabled App"})
	if err != nil {
		t.Fatalf("CreateApp() error = %v", err)
	}
	key, err := svc.CreateAppKey(ctx, CreateAppKeyInput{AppID: app.ID, Name: "primary"})
	if err != nil {
		t.Fatalf("CreateAppKey() error = %v", err)
	}
	if _, err := svc.DisableApp(ctx, app.ID); err != nil {
		t.Fatalf("DisableApp() error = %v", err)
	}
	if _, err := svc.CreateAppKey(ctx, CreateAppKeyInput{AppID: app.ID, Name: "blocked"}); !errors.Is(err, ErrAppDisabled) {
		t.Fatalf("expected disabled app to reject key create, got %v", err)
	}
	_, _, err = svc.AuthenticateAppKey(ctx, key.Token)
	if !errors.Is(err, ErrAppDisabled) {
		t.Fatalf("expected disabled app to reject auth, got %v", err)
	}
}
