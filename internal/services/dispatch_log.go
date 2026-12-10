package services

import (
	"context"
	"sort"
	"strings"

	"github.com/automax/registry/internal/models"
	"github.com/automax/registry/internal/repository"
	"github.com/google/uuid"
)

type DispatchLogService struct {
	repo      repository.DispatchLogRepository
	alerts    repository.FireStationAlertRepository
	resources repository.ResourceRepository
}

func NewDispatchLogService(repo repository.DispatchLogRepository) *DispatchLogService {
	return &DispatchLogService{repo: repo}
}

func (s *DispatchLogService) UseFireStations(alerts repository.FireStationAlertRepository, resources repository.ResourceRepository) {
	if s == nil {
		return
	}
	s.alerts = alerts
	s.resources = resources
}

func (s *DispatchLogService) List(ctx context.Context, filter models.DispatchLogFilter) ([]models.DispatchLogResponse, error) {
	rows, err := s.repo.List(ctx, filter)
	if err != nil {
		return nil, err
	}
	stations := s.stationsByIncident(ctx, rows)
	units := s.unitsByResource(ctx, rows)
	stationUnits, err := s.unitsAtStation(ctx, rows)
	if err != nil {
		return nil, err
	}
	offered := map[unitKey]struct{}{}
	for _, row := range rows {
		if row.ToStatus != nil && *row.ToStatus == models.DispatchOffered {
			offered[unitKey{incident: logID(row.IncidentID), resource: logID(row.ResourceID)}] = struct{}{}
		}
	}
	expanded := map[unitKey]struct{}{}
	out := make([]models.DispatchLogResponse, 0, len(rows))
	for _, row := range rows {
		if row.Action == models.DispatchLogIncidentAssigned && row.FireStationID != nil {
			stationID := *row.FireStationID
			atStation := stationUnits[stationID]
			if len(atStation) == 0 {
				out = append(out, finishLog(row.Response()))
				continue
			}
			incidentID := logID(row.IncidentID)
			key := unitKey{incident: incidentID, resource: stationID}
			if _, done := expanded[key]; done {
				continue
			}
			expanded[key] = struct{}{}
			for _, unit := range atStation {
				if _, ok := offered[unitKey{incident: incidentID, resource: unit.id}]; ok {
					continue
				}
				name := unit.name
				resourceID := unit.id
				offeredStatus := models.DispatchOffered
				out = append(out, finishLog(models.DispatchLogResponse{
					ID:              uuid.New(),
					IncidentID:      row.IncidentID,
					ResourceID:      &resourceID,
					UnitName:        &name,
					Action:          dispatchDetailRequested,
					ToStatus:        &offeredStatus,
					FireStationID:   row.FireStationID,
					FireStationName: row.FireStationName,
					UserName:        row.UserName,
					Source:          row.Source,
					CreatedAt:       row.CreatedAt,
				}))
			}
			continue
		}
		item := row.Response()
		unit := units[logID(row.ResourceID)]
		item.UnitName = textPtr(unit.name)
		if item.FireStationID == nil {
			item.FireStationID, item.FireStationName = pickFireStation(stations[logID(row.IncidentID)], unit.home)
		}
		if action := detailAction(row.Action, row.ToStatus); action != "" {
			item.Action = action
		}
		out = append(out, finishLog(item))
	}
	return out, nil
}

// finishLog fills the user and the source when an older row did not store them.
// The user is the person who accepted, when that is all the row recorded.
// The source is Driver for an accept, a complete, or a reject, and Dispatcher otherwise.
func finishLog(item models.DispatchLogResponse) models.DispatchLogResponse {
	if item.UserName == nil {
		item.UserName = item.AcceptedByName
	}
	if item.Source == nil || strings.TrimSpace(*item.Source) == "" {
		src := dispatchLogSource(item.Action, item.ToStatus)
		item.Source = &src
	}
	return item
}

func dispatchLogSource(action string, to *string) string {
	shown := action
	if mapped := detailAction(action, to); mapped != "" {
		shown = mapped
	}
	switch shown {
	case models.DispatchAccepted, models.DispatchCompleted, models.DispatchRejected:
		return models.DispatchSourceDriver
	default:
		return models.DispatchSourceDispatcher
	}
}

const dispatchDetailRequested = "requested"

func detailAction(action string, to *string) string {
	if to == nil || (action != models.DispatchLogCreated && action != models.DispatchLogStatusChanged) {
		return ""
	}
	switch *to {
	case models.DispatchOffered:
		return dispatchDetailRequested
	case models.DispatchAccepted:
		return "accepted"
	case models.DispatchCompleted:
		return "completed"
	case models.DispatchRejected:
		return "rejected"
	case models.DispatchExpired:
		return "expired"
	case models.DispatchCancelled:
		return "cancelled"
	default:
		return ""
	}
}

// RecordUnitStation writes the drag of a unit onto or off a fire station.
func (s *DispatchLogService) RecordUnitStation(ctx context.Context, resourceID, stationID uuid.UUID, stationName string, assigned bool) error {
	if s == nil || s.repo == nil || resourceID == uuid.Nil || stationID == uuid.Nil {
		return nil
	}
	action := models.DispatchLogStationUnassigned
	if assigned {
		action = models.DispatchLogStationAssigned
	}
	resource := resourceID
	station := stationID
	source := models.DispatchSourceDispatcher
	return s.repo.Create(ctx, &models.DispatchLog{
		ResourceID:      &resource,
		FireStationID:   &station,
		FireStationName: textPtr(stationName),
		Action:          action,
		Source:          &source,
	})
}

// RecordIncidentStation writes that an incident was assigned to a fire station.
func (s *DispatchLogService) RecordIncidentStation(ctx context.Context, incidentID, stationID uuid.UUID, stationName, userName string) error {
	if s == nil || s.repo == nil || incidentID == uuid.Nil || stationID == uuid.Nil {
		return nil
	}
	incident := incidentID
	station := stationID
	source := models.DispatchSourceDispatcher
	return s.repo.Create(ctx, &models.DispatchLog{
		IncidentID:      &incident,
		FireStationID:   &station,
		FireStationName: textPtr(stationName),
		Action:          models.DispatchLogIncidentAssigned,
		UserName:        textPtr(userName),
		Source:          &source,
	})
}

func (s *DispatchLogService) stationsByIncident(ctx context.Context, rows []models.DispatchLog) map[uuid.UUID][]models.DispatchFireStation {
	out := map[uuid.UUID][]models.DispatchFireStation{}
	if s == nil || s.alerts == nil {
		return out
	}
	seen := map[uuid.UUID]struct{}{}
	for _, row := range rows {
		incidentID := logID(row.IncidentID)
		if incidentID == uuid.Nil {
			continue
		}
		if _, ok := seen[incidentID]; ok {
			continue
		}
		seen[incidentID] = struct{}{}
		alerts, err := s.alerts.ListByIncident(ctx, incidentID)
		if err != nil {
			continue
		}
		stations := make([]models.DispatchFireStation, 0, len(alerts))
		for _, alert := range alerts {
			stations = append(stations, models.DispatchFireStation{
				ID:   alert.ServicePointID,
				Name: alert.Name,
			})
		}
		out[incidentID] = stations
	}
	return out
}

type loggedUnit struct {
	home *uuid.UUID
	name string
}

func (s *DispatchLogService) unitsByResource(ctx context.Context, rows []models.DispatchLog) map[uuid.UUID]loggedUnit {
	out := map[uuid.UUID]loggedUnit{}
	if s == nil || s.resources == nil {
		return out
	}
	for _, row := range rows {
		resourceID := logID(row.ResourceID)
		if resourceID == uuid.Nil {
			continue
		}
		if _, ok := out[resourceID]; ok {
			continue
		}
		resource, err := s.resources.FindByID(ctx, resourceID)
		if err != nil {
			out[resourceID] = loggedUnit{}
			continue
		}
		unit := loggedUnit{name: resource.Name}
		if resource.ServicePointID != nil && *resource.ServicePointID != uuid.Nil {
			unit.home = resource.ServicePointID
		}
		out[resourceID] = unit
	}
	return out
}

type stationUnit struct {
	id   uuid.UUID
	name string
}

type unitKey struct {
	incident uuid.UUID
	resource uuid.UUID
}

// unitsAtStation is the units whose home station is on an incident assignment row.
func (s *DispatchLogService) unitsAtStation(ctx context.Context, rows []models.DispatchLog) (map[uuid.UUID][]stationUnit, error) {
	out := map[uuid.UUID][]stationUnit{}
	if s == nil || s.resources == nil {
		return out, nil
	}
	for _, row := range rows {
		if row.Action != models.DispatchLogIncidentAssigned || row.FireStationID == nil || *row.FireStationID == uuid.Nil {
			continue
		}
		stationID := *row.FireStationID
		if _, ok := out[stationID]; ok {
			continue
		}
		found, _, err := s.resources.List(ctx, models.ResourceListFilter{ServicePointID: &stationID})
		if err != nil {
			return nil, err
		}
		units := make([]stationUnit, 0, len(found))
		for _, unit := range found {
			name := strings.TrimSpace(unit.Name)
			if name == "" || !unit.IsActive {
				continue
			}
			units = append(units, stationUnit{id: unit.ID, name: name})
		}
		sort.Slice(units, func(i, j int) bool {
			if units[i].name == units[j].name {
				return units[i].id.String() < units[j].id.String()
			}
			return units[i].name < units[j].name
		})
		out[stationID] = units
	}
	return out, nil
}

func logID(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}

func pickFireStation(alerted []models.DispatchFireStation, home *uuid.UUID) (*uuid.UUID, *string) {
	if home != nil {
		for _, station := range alerted {
			if station.ID == *home {
				name := station.Name
				id := station.ID
				return &id, &name
			}
		}
	}
	if len(alerted) == 1 {
		name := alerted[0].Name
		id := alerted[0].ID
		return &id, &name
	}
	return nil, nil
}
