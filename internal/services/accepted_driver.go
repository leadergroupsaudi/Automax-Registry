package services

import (
	"context"
	"strings"

	"github.com/automax/registry/internal/models"
	"github.com/automax/registry/internal/repository"
	"github.com/google/uuid"
)

type AcceptedDriverService struct {
	logs      repository.DispatchLogRepository
	drivers   repository.DriverRepository
	resources repository.ResourceRepository
}

func NewAcceptedDriverService(logs repository.DispatchLogRepository, drivers repository.DriverRepository, resources repository.ResourceRepository) *AcceptedDriverService {
	return &AcceptedDriverService{logs: logs, drivers: drivers, resources: resources}
}

// List returns the driver for each incident that a unit has accepted.
// The unit's driver is used when the unit has one. Otherwise the name recorded on the accept is used.
func (s *AcceptedDriverService) List(ctx context.Context, incidentIDs []uuid.UUID) ([]models.AcceptedDriver, error) {
	if len(incidentIDs) == 0 {
		return []models.AcceptedDriver{}, nil
	}
	if len(incidentIDs) > 100 {
		return nil, Invalid("validation failed", map[string]string{"incident_ids": "incident_ids must contain at most 100 ids"})
	}
	rows, err := s.logs.LatestAccepted(ctx, incidentIDs)
	if err != nil {
		return nil, err
	}
	out := make([]models.AcceptedDriver, 0, len(rows))
	for _, row := range rows {
		item, ok := s.driverFor(ctx, row)
		if !ok {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *AcceptedDriverService) driverFor(ctx context.Context, row models.DispatchLog) (models.AcceptedDriver, bool) {
	item := models.AcceptedDriver{IncidentID: logID(row.IncidentID)}
	if item.IncidentID == uuid.Nil {
		return item, false
	}
	if id, name, ok := s.unitDriver(ctx, logID(row.ResourceID)); ok {
		item.DriverUserID = &id
		item.DriverName = name
		return item, true
	}
	if row.AcceptedByName != nil {
		item.DriverName = strings.TrimSpace(*row.AcceptedByName)
	}
	if row.AcceptedByID != nil && *row.AcceptedByID != uuid.Nil {
		id := *row.AcceptedByID
		item.DriverUserID = &id
		if item.DriverName == "" {
			item.DriverName = s.driverName(ctx, id)
		}
	}
	if item.DriverName == "" && item.DriverUserID == nil {
		return item, false
	}
	return item, true
}

func (s *AcceptedDriverService) unitDriver(ctx context.Context, resourceID uuid.UUID) (uuid.UUID, string, bool) {
	if s == nil || s.resources == nil || resourceID == uuid.Nil {
		return uuid.Nil, "", false
	}
	resource, err := s.resources.FindByID(ctx, resourceID)
	if err != nil || resource.DriverUserID == nil || *resource.DriverUserID == uuid.Nil {
		return uuid.Nil, "", false
	}
	return *resource.DriverUserID, s.driverName(ctx, *resource.DriverUserID), true
}

func (s *AcceptedDriverService) driverName(ctx context.Context, userID uuid.UUID) string {
	if s == nil || s.drivers == nil || userID == uuid.Nil {
		return ""
	}
	row, err := s.drivers.FindByUniqueID(ctx, userID.String())
	if err != nil || row == nil {
		return ""
	}
	return strings.TrimSpace(row.Name)
}
