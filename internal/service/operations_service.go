package service

import (
	"context"
	"time"

	"gonotify/internal/domain"
	"gonotify/internal/repository"
)

type AuditService struct {
	repo repository.AuditRepository
	id   IDGenerator
	now  func() time.Time
}

type AuditInput struct {
	Actor        string
	Action       string
	ResourceType string
	ResourceID   string
	AppID        string
	Details      map[string]any
}

func NewAuditService(repo repository.AuditRepository) *AuditService {
	return &AuditService{repo: repo, id: NewRandomIDGenerator("audit"), now: time.Now().UTC}
}

func (s *AuditService) WithIDGenerator(generator IDGenerator) *AuditService {
	if generator != nil {
		s.id = generator
	}
	return s
}

func (s *AuditService) Record(ctx context.Context, input AuditInput) error {
	actor := input.Actor
	if actor == "" {
		actor = "operator"
	}
	id, err := s.id()
	if err != nil {
		return err
	}
	return s.repo.RecordAuditLog(ctx, domain.AuditLog{ID: id, Actor: actor, Action: input.Action, ResourceType: input.ResourceType, ResourceID: input.ResourceID, AppID: input.AppID, Details: clonePayload(input.Details), CreatedAt: s.now()})
}

func (s *AuditService) List(ctx context.Context, filter domain.AuditLogFilter) ([]domain.AuditLog, error) {
	return s.repo.ListAuditLogs(ctx, filter)
}

type OperationsService struct {
	repo repository.DeliveryRepository
}

func NewOperationsService(repo repository.DeliveryRepository) *OperationsService {
	return &OperationsService{repo: repo}
}

func (s *OperationsService) Cleanup(ctx context.Context, input domain.CleanupInput) (domain.CleanupResult, error) {
	return s.repo.Cleanup(ctx, input)
}
