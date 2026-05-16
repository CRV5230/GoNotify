package service

import (
	"context"
	"errors"
	"time"

	"gonotify/internal/domain"
	"gonotify/internal/repository"
)

type DeliveryService struct {
	repo repository.DeliveryRepository
	now  func() time.Time
}

func NewDeliveryService(repo repository.DeliveryRepository) *DeliveryService {
	return &DeliveryService{repo: repo, now: time.Now().UTC}
}

func (s *DeliveryService) ListDeliveries(ctx context.Context, filter domain.DeliveryFilter) ([]domain.DeliverySummary, error) {
	return s.repo.ListDeliveries(ctx, filter)
}

func (s *DeliveryService) GetDelivery(ctx context.Context, id string) (domain.DeliveryDetail, error) {
	detail, err := s.repo.GetDelivery(ctx, id)
	if err != nil {
		if errors.Is(err, repository.ErrDeliveryNotFound) {
			return domain.DeliveryDetail{}, ErrDeliveryNotFound
		}
		return domain.DeliveryDetail{}, err
	}
	return detail, nil
}

func (s *DeliveryService) RetryDelivery(ctx context.Context, id string) (domain.Delivery, error) {
	delivery, err := s.repo.RetryDelivery(ctx, id, s.now())
	return mapDeliveryActionError(delivery, err)
}

func (s *DeliveryService) ReplayDelivery(ctx context.Context, id string) (domain.Delivery, error) {
	delivery, err := s.repo.ReplayDelivery(ctx, id, s.now())
	return mapDeliveryActionError(delivery, err)
}

func (s *DeliveryService) CancelDelivery(ctx context.Context, id string) (domain.Delivery, error) {
	delivery, err := s.repo.CancelDelivery(ctx, id, s.now())
	return mapDeliveryActionError(delivery, err)
}

func (s *DeliveryService) ReplayDeadLetters(ctx context.Context, appID string, limit int) (domain.ReplayDeadLettersResult, error) {
	return s.repo.ReplayDeadLetters(ctx, domain.ReplayDeadLettersInput{AppID: appID, Limit: limit, RequestedAt: s.now()})
}

func mapDeliveryActionError(delivery domain.Delivery, err error) (domain.Delivery, error) {
	if err == nil {
		return delivery, nil
	}
	if errors.Is(err, repository.ErrDeliveryNotFound) {
		return domain.Delivery{}, ErrDeliveryNotFound
	}
	if errors.Is(err, repository.ErrDeliveryDuplicateSuppressed) {
		return domain.Delivery{}, ErrDeliveryDuplicateSuppressed
	}
	if errors.Is(err, repository.ErrDeliveryConflict) {
		return domain.Delivery{}, ErrDeliveryConflict
	}
	return domain.Delivery{}, err
}
