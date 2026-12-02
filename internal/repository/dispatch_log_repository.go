package repository

import (
	"context"

	"github.com/automax/registry/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type DispatchLogRepository interface {
	Create(ctx context.Context, row *models.DispatchLog) error
	List(ctx context.Context, filter models.DispatchLogFilter) ([]models.DispatchLog, error)
	LatestAccepted(ctx context.Context, incidentIDs []uuid.UUID) ([]models.DispatchLog, error)
}

type dispatchLogRepository struct{ db *gorm.DB }

func NewDispatchLogRepository(db *gorm.DB) DispatchLogRepository {
	return &dispatchLogRepository{db: db}
}

func (r *dispatchLogRepository) Create(ctx context.Context, row *models.DispatchLog) error {
	return r.db.WithContext(ctx).Create(row).Error
}

func (r *dispatchLogRepository) List(ctx context.Context, filter models.DispatchLogFilter) ([]models.DispatchLog, error) {
	q := r.db.WithContext(ctx).Model(&models.DispatchLog{})
	if filter.IncidentID != nil {
		q = q.Where("incident_id = ?", *filter.IncidentID)
	}
	if filter.ResourceID != nil {
		q = q.Where("resource_id = ?", *filter.ResourceID)
	}
	if filter.AssignmentID != nil {
		q = q.Where("assignment_id = ?", *filter.AssignmentID)
	}
	if filter.FireStationID != nil {
		q = q.Where("fire_station_id = ?", *filter.FireStationID)
	}
	var rows []models.DispatchLog
	err := q.Order("created_at ASC, id ASC").Find(&rows).Error
	return rows, err
}

// LatestAccepted returns the newest accepted row for each incident.
// A master accept is chosen ahead of a supporting accept.
func (r *dispatchLogRepository) LatestAccepted(ctx context.Context, incidentIDs []uuid.UUID) ([]models.DispatchLog, error) {
	if len(incidentIDs) == 0 {
		return nil, nil
	}
	var rows []models.DispatchLog
	err := r.db.WithContext(ctx).Raw(`
		SELECT DISTINCT ON (incident_id)
			id, assignment_id, incident_id, resource_id, role,
			accepted_by_id, accepted_by_name, created_at
		FROM dispatch_log
		WHERE incident_id IN ? AND to_status = ?
		ORDER BY incident_id, (role = 'master') DESC NULLS LAST, created_at DESC, id DESC
	`, incidentIDs, models.DispatchAccepted).Scan(&rows).Error
	return rows, err
}
