package services

import (
	"context"
	"log"
	"sort"

	"github.com/automax/registry/internal/models"
	"github.com/automax/registry/internal/repository"
	"github.com/google/uuid"
)

type stationUnitLister interface {
	List(ctx context.Context, filter models.ResourceListFilter) ([]models.Resource, int64, error)
}

type FireStationAlertService struct {
	points      repository.ServicePointRepository
	alerts      repository.FireStationAlertRepository
	logs        *DispatchLogService
	resources   stationUnitLister
	assignments *DispatchAssignmentService
}

func NewFireStationAlertService(points repository.ServicePointRepository, alerts repository.FireStationAlertRepository) *FireStationAlertService {
	return &FireStationAlertService{points: points, alerts: alerts}
}

func (s *FireStationAlertService) UseDispatchLog(logs *DispatchLogService) {
	if s == nil {
		return
	}
	s.logs = logs
}

func (s *FireStationAlertService) UseAssignments(assignments *DispatchAssignmentService) {
	if s == nil {
		return
	}
	s.assignments = assignments
}

func (s *FireStationAlertService) UseResources(resources stationUnitLister) {
	if s == nil {
		return
	}
	s.resources = resources
}

func (s *FireStationAlertService) Alert(ctx context.Context, incidentID uuid.UUID, req models.FireStationAlertRequest) (*models.FireStationAlertResult, error) {
	if incidentID == uuid.Nil {
		return nil, Invalid("validation failed", map[string]string{"incident_id": "incident_id is required"})
	}
	if req.DepartmentID == uuid.Nil {
		return nil, Invalid("validation failed", map[string]string{"department_id": "department_id is required"})
	}
	return s.record(ctx, incidentID, req)
}

// AlertSelection records an alert for the stations the dispatcher checked.
// The create-incident screen alerts before the incident exists, so incident_id may be empty.
func (s *FireStationAlertService) AlertSelection(ctx context.Context, req models.FireStationAlertRequest) (*models.FireStationAlertResult, error) {
	incidentID := uuid.Nil
	if req.IncidentID != nil {
		incidentID = *req.IncidentID
	}
	if req.All && req.DepartmentID == uuid.Nil {
		return nil, Invalid("validation failed", map[string]string{"department_id": "department_id is required"})
	}
	return s.record(ctx, incidentID, req)
}

func (s *FireStationAlertService) List(ctx context.Context, incidentID uuid.UUID) ([]models.FireStationAlertResponse, error) {
	if incidentID == uuid.Nil {
		return nil, Invalid("validation failed", map[string]string{"incident_id": "incident_id is required"})
	}
	rows, err := s.alerts.ListByIncident(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	out := make([]models.FireStationAlertResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.Response())
	}
	return s.withUnits(ctx, out)
}

func (s *FireStationAlertService) record(ctx context.Context, incidentID uuid.UUID, req models.FireStationAlertRequest) (*models.FireStationAlertResult, error) {
	stations, err := s.stations(ctx, req)
	if err != nil {
		return nil, err
	}
	var incident *uuid.UUID
	if incidentID != uuid.Nil {
		incident = &incidentID
	}
	rows := make([]models.FireStationAlert, 0, len(stations))
	ids := make([]uuid.UUID, 0, len(stations))
	for _, station := range stations {
		rows = append(rows, models.FireStationAlert{
			IncidentID:     incident,
			ServicePointID: station.ID,
			DepartmentID:   station.DepartmentID,
		})
		ids = append(ids, station.ID)
	}
	if incidentID != uuid.Nil {
		assigned, err := s.assignedStations(ctx, incidentID)
		if err != nil {
			return nil, err
		}
		if len(assigned) > 0 {
			different := false
			for _, id := range ids {
				if _, ok := assigned[id]; !ok {
					different = true
					break
				}
			}
			if different {
				return nil, Conflict("incident is already assigned to another fire station")
			}
			return nil, Conflict("incident is already assigned to this fire station")
		}
	}
	if err := s.alerts.Save(ctx, rows); err != nil {
		log.Printf("registry: fire station alert failed incident_id=%s err=%v", incidentID, err)
		return nil, err
	}
	stored, err := s.alerts.ListSelected(ctx, incident, ids)
	if err != nil {
		return nil, err
	}
	alerted, err := s.withUnits(ctx, responsesFor(stored, stations))
	if err != nil {
		return nil, err
	}
	if err := s.recordLogs(ctx, incidentID, alerted, req.UserName); err != nil {
		log.Printf("registry: fire station assignment log failed incident_id=%s err=%v", incidentID, err)
		return nil, err
	}
	log.Printf("registry: fire stations alerted incident_id=%s department_id=%s count=%d", incidentID, req.DepartmentID, len(alerted))
	return &models.FireStationAlertResult{IncidentID: incident, Alerted: alerted}, nil
}

// assignedStations is every fire station this incident is already assigned to.
// An alert row counts, and so does an incident_assigned log left from an earlier assignment.
func (s *FireStationAlertService) assignedStations(ctx context.Context, incidentID uuid.UUID) (map[uuid.UUID]struct{}, error) {
	assigned := map[uuid.UUID]struct{}{}
	rows, err := s.alerts.ListByIncident(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		assigned[row.ServicePointID] = struct{}{}
	}
	if s.logs == nil {
		return assigned, nil
	}
	incident := incidentID
	logged, err := s.logs.List(ctx, models.DispatchLogFilter{IncidentID: &incident})
	if err != nil {
		return nil, err
	}
	for _, row := range logged {
		if row.Action == models.DispatchLogIncidentAssigned && row.FireStationID != nil && *row.FireStationID != uuid.Nil {
			assigned[*row.FireStationID] = struct{}{}
		}
	}
	return assigned, nil
}

func (s *FireStationAlertService) recordLogs(ctx context.Context, incidentID uuid.UUID, alerted []models.FireStationAlertResponse, userName string) error {
	if s == nil || s.logs == nil || incidentID == uuid.Nil {
		return nil
	}
	for _, station := range alerted {
		if err := s.logs.RecordIncidentStation(ctx, incidentID, station.ServicePointID, station.Name, userName); err != nil {
			return err
		}
		if s.assignments == nil {
			continue
		}
		if err := s.assignments.OfferStationUnits(ctx, incidentID, station.ServicePointID, userName); err != nil {
			log.Printf("registry: station unit offer failed incident_id=%s station_id=%s err=%v", incidentID, station.ServicePointID, err)
			return err
		}
	}
	return nil
}

func (s *FireStationAlertService) stations(ctx context.Context, req models.FireStationAlertRequest) ([]models.ServicePoint, error) {
	if req.All {
		active := true
		rows, _, err := s.points.List(ctx, models.ServicePointListFilter{
			DepartmentID: &req.DepartmentID,
			Active:       &active,
		})
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			return nil, Invalid("validation failed", map[string]string{"department_id": "no active fire stations"})
		}
		return rows, nil
	}
	ids := make([]uuid.UUID, 0, len(req.ServicePointIDs))
	for _, id := range uniqueUUIDs(req.ServicePointIDs) {
		if id != uuid.Nil {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, Invalid("validation failed", map[string]string{"service_point_ids": "service_point_ids is required"})
	}
	fields := map[string]string{}
	stations := make([]models.ServicePoint, 0, len(ids))
	for _, id := range ids {
		row, err := s.points.FindByID(ctx, id)
		if repository.IsNotFound(err) {
			fields[id.String()] = "fire station not found"
			continue
		}
		if err != nil {
			return nil, err
		}
		if !row.IsActive {
			fields[id.String()] = "fire station is not active"
			continue
		}
		if req.DepartmentID != uuid.Nil && row.DepartmentID != req.DepartmentID {
			fields[id.String()] = "fire station is not in this department"
			continue
		}
		stations = append(stations, *row)
	}
	if len(fields) > 0 {
		return nil, Invalid("validation failed", fields)
	}
	return stations, nil
}

func (s *FireStationAlertService) withUnits(ctx context.Context, rows []models.FireStationAlertResponse) ([]models.FireStationAlertResponse, error) {
	if rows == nil {
		rows = []models.FireStationAlertResponse{}
	}
	for i := range rows {
		if rows[i].Units == nil {
			rows[i].Units = []models.FireStationUnit{}
		}
	}
	if s == nil || s.resources == nil {
		return rows, nil
	}
	for i := range rows {
		stationID := rows[i].ServicePointID
		units, _, err := s.resources.List(ctx, models.ResourceListFilter{ServicePointID: &stationID})
		if err != nil {
			return nil, err
		}
		details := make([]models.FireStationUnit, 0, len(units))
		for _, unit := range units {
			details = append(details, models.FireStationUnit{
				ID:       unit.ID,
				Name:     unit.Name,
				UnitCode: unit.UnitCode,
				UniqueID: unit.UniqueID,
				Status:   unit.Status,
			})
		}
		sort.Slice(details, func(a, b int) bool {
			if details[a].Name == details[b].Name {
				return details[a].ID.String() < details[b].ID.String()
			}
			return details[a].Name < details[b].Name
		})
		rows[i].Units = details
	}
	return rows, nil
}

func responsesFor(stored []models.FireStationAlert, requested []models.ServicePoint) []models.FireStationAlertResponse {
	want := map[uuid.UUID]struct{}{}
	for _, station := range requested {
		want[station.ID] = struct{}{}
	}
	out := make([]models.FireStationAlertResponse, 0, len(requested))
	for _, row := range stored {
		if _, ok := want[row.ServicePointID]; !ok {
			continue
		}
		out = append(out, row.Response())
	}
	return out
}
