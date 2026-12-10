package integration

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

func TestDispatchLog(t *testing.T) {
	truncate(t)
	app := newApp(nil)
	dept := uuid.New().String()
	incident := uuid.New().String()

	typeID := dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/dispatch/resource-types", fmt.Sprintf(
		`{"name":"Engine","department_id":"%s"}`, dept)), http.StatusCreated))
	thingID := dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/registry/things", fmt.Sprintf(
		`{"name":"Engine 12","type":"vehicle","department_id":"%s"}`, dept)), http.StatusCreated))
	resourceID := dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/dispatch/resources", fmt.Sprintf(
		`{"thing_id":"%s","resource_type_id":"%s","name":"Engine 12","unique_id":"UNIT-12","plate_number":"ENG-1012","chassis_number":"CHS1012"}`, thingID, typeID)), http.StatusCreated))
	pointID := dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/dispatch/service-points", fmt.Sprintf(
		`{"name":"Station 9","department_id":"%s","radio_id":"S9","location":{"lat":12.97,"lng":77.59}}`, dept)), http.StatusCreated))
	requireStatus(t, do(t, app, http.MethodPost, "/dispatch/incidents/"+incident+"/fire-station-alerts", fmt.Sprintf(
		`{"department_id":"%s","all":false,"service_point_ids":["%s"]}`, dept, pointID)), http.StatusOK)

	assignedStation := requireStatus(t, do(t, app, http.MethodGet, "/dispatch/logs?incident_id="+incident, ""), http.StatusOK)
	assignedRows, _ := assignedStation["data"].([]any)
	if len(assignedRows) != 1 {
		t.Fatalf("incident station log %#v", assignedStation["data"])
	}
	assignedItem, _ := assignedRows[0].(map[string]any)
	if assignedItem["action"] != "incident_assigned" || assignedItem["fire_station_id"] != pointID || assignedItem["fire_station_name"] != "Station 9" || assignedItem["resource_id"] != nil || assignedItem["unit_name"] != nil || assignedItem["assignment_id"] != nil {
		t.Fatalf("incident station row %#v", assignedItem)
	}
	requireStatus(t, do(t, app, http.MethodGet, "/dispatch/logs?incident_id=nope", ""), http.StatusBadRequest)

	body := fmt.Sprintf(`{"incident_id":"%s","resource_id":"%s","role":"master","status":"offered"}`, incident, resourceID)
	created := requireStatus(t, do(t, app, http.MethodPost, "/dispatch/assignments", body), http.StatusCreated)
	assignmentID := dataID(t, created)

	requireStatus(t, do(t, app, http.MethodPut, "/dispatch/assignments/"+assignmentID, body), http.StatusOK)
	acceptedBy := uuid.New().String()
	accepted := fmt.Sprintf(`{"incident_id":"%s","resource_id":"%s","role":"master","status":"accepted","accepted_by_id":"%s","accepted_by_name":"Amina Noor"}`, incident, resourceID, acceptedBy)
	requireStatus(t, do(t, app, http.MethodPut, "/dispatch/assignments/"+assignmentID, accepted), http.StatusOK)
	supporting := fmt.Sprintf(`{"incident_id":"%s","resource_id":"%s","role":"supporting","status":"accepted"}`, incident, resourceID)
	requireStatus(t, do(t, app, http.MethodPut, "/dispatch/assignments/"+assignmentID, supporting), http.StatusOK)
	requireStatus(t, do(t, app, http.MethodDelete, "/dispatch/assignments/"+assignmentID, ""), http.StatusOK)

	listed := requireStatus(t, do(t, app, http.MethodGet, "/dispatch/logs?incident_id="+incident, ""), http.StatusOK)
	rows, _ := listed["data"].([]any)
	if len(rows) != 5 {
		t.Fatalf("log rows = %d %#v", len(rows), listed["data"])
	}
	rows = rows[1:]
	want := []struct{ action, from, to, role string }{
		{"requested", "", "offered", "master"},
		{"accepted", "offered", "accepted", "master"},
		{"updated", "accepted", "accepted", "supporting"},
		{"deleted", "accepted", "", "supporting"},
	}
	for i, row := range rows {
		item, _ := row.(map[string]any)
		if item["action"] != want[i].action || item["role"] != want[i].role || item["assignment_id"] != assignmentID || item["resource_id"] != resourceID || item["unit_name"] != "Engine 12" {
			t.Fatalf("row %d %#v", i, item)
		}
		if item["fire_station_id"] != pointID || item["fire_station_name"] != "Station 9" || item["fire_stations"] != nil {
			t.Fatalf("row %d station %#v", i, item)
		}
		if i == 1 {
			if item["accepted_by_id"] != acceptedBy || item["accepted_by_name"] != "Amina Noor" || item["user_name"] != "Amina Noor" || item["source"] != "Driver" {
				t.Fatalf("row %d acceptor %#v", i, item)
			}
		} else if item["accepted_by_id"] != nil || item["accepted_by_name"] != nil {
			t.Fatalf("row %d should not name an acceptor %#v", i, item)
		}
		if i == 0 && (item["source"] != "Dispatcher" || item["user_name"] != nil) {
			t.Fatalf("row %d request %#v", i, item)
		}
		if got, _ := item["from_status"].(string); got != want[i].from {
			t.Fatalf("row %d from_status %#v", i, item["from_status"])
		}
		if got, _ := item["to_status"].(string); got != want[i].to {
			t.Fatalf("row %d to_status %#v", i, item["to_status"])
		}
	}

	byAssignment := requireStatus(t, do(t, app, http.MethodGet, "/dispatch/logs?assignment_id="+assignmentID, ""), http.StatusOK)
	if rows, _ := byAssignment["data"].([]any); len(rows) != 4 {
		t.Fatalf("assignment log %#v", byAssignment["data"])
	}
	other := requireStatus(t, do(t, app, http.MethodGet, "/dispatch/logs?incident_id="+uuid.New().String(), ""), http.StatusOK)
	if rows, _ := other["data"].([]any); len(rows) != 0 {
		t.Fatalf("other incident %#v", other["data"])
	}
}

func TestDispatchLogStationDrop(t *testing.T) {
	truncate(t)
	app := newApp(nil)
	dept := uuid.New().String()
	typeID := dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/dispatch/resource-types", fmt.Sprintf(
		`{"name":"Engine","department_id":"%s"}`, dept)), http.StatusCreated))
	thingID := dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/registry/things", fmt.Sprintf(
		`{"name":"Engine 4","type":"vehicle","department_id":"%s"}`, dept)), http.StatusCreated))
	resourceID := dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/dispatch/resources", fmt.Sprintf(
		`{"thing_id":"%s","resource_type_id":"%s","name":"Engine 4","unique_id":"UNIT-4","plate_number":"ENG-1004","chassis_number":"CHS1004"}`, thingID, typeID)), http.StatusCreated))
	stationA := dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/dispatch/service-points", fmt.Sprintf(
		`{"name":"Station A","department_id":"%s","radio_id":"A1","location":{"lat":12.97,"lng":77.59}}`, dept)), http.StatusCreated))
	stationB := dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/dispatch/service-points", fmt.Sprintf(
		`{"name":"Station B","department_id":"%s","radio_id":"B1","location":{"lat":12.98,"lng":77.60}}`, dept)), http.StatusCreated))

	none := requireStatus(t, do(t, app, http.MethodGet, "/dispatch/logs?resource_id="+resourceID, ""), http.StatusOK)
	if rows, _ := none["data"].([]any); len(rows) != 0 {
		t.Fatalf("log before drop %#v", none["data"])
	}

	putStation := func(id, name, resources string) {
		t.Helper()
		requireStatus(t, do(t, app, http.MethodPut, "/dispatch/service-points/"+id, fmt.Sprintf(
			`{"name":"%s","department_id":"%s","location":{"lat":12.97,"lng":77.59},"resource_ids":[%s]}`, name, dept, resources)), http.StatusOK)
	}
	putStation(stationA, "Station A", `"`+resourceID+`"`)
	dropped := logRows(t, requireStatus(t, do(t, app, http.MethodGet, "/dispatch/logs?resource_id="+resourceID, ""), http.StatusOK))
	if len(dropped) != 1 || dropped[0]["action"] != "station_assigned" || dropped[0]["fire_station_id"] != stationA || dropped[0]["fire_station_name"] != "Station A" || dropped[0]["unit_name"] != "Engine 4" || dropped[0]["assignment_id"] != nil {
		t.Fatalf("drop %#v", dropped)
	}

	putStation(stationB, "Station B", `"`+resourceID+`"`)
	moved := logRows(t, requireStatus(t, do(t, app, http.MethodGet, "/dispatch/logs?resource_id="+resourceID, ""), http.StatusOK))
	if !hasLog(moved, "station_unassigned", stationA) || !hasLog(moved, "station_assigned", stationB) {
		t.Fatalf("move %#v", moved)
	}

	putStation(stationB, "Station B", "")
	removed := logRows(t, requireStatus(t, do(t, app, http.MethodGet, "/dispatch/logs?fire_station_id="+stationB, ""), http.StatusOK))
	if !hasLog(removed, "station_assigned", stationB) || !hasLog(removed, "station_unassigned", stationB) {
		t.Fatalf("remove %#v", removed)
	}

	requireStatus(t, do(t, app, http.MethodPut, "/dispatch/resources/"+resourceID, fmt.Sprintf(
		`{"thing_id":"%s","resource_type_id":"%s","name":"Engine 4","unique_id":"UNIT-4","plate_number":"ENG-1004","chassis_number":"CHS1004","service_point_id":"%s"}`, thingID, typeID, stationA)), http.StatusOK)
	again := logRows(t, requireStatus(t, do(t, app, http.MethodGet, "/dispatch/logs?resource_id="+resourceID, ""), http.StatusOK))
	if countLog(again, "station_assigned", stationA) != 2 {
		t.Fatalf("unit update %#v", again)
	}

	incident := uuid.New().String()
	requireStatus(t, do(t, app, http.MethodPost, "/dispatch/incidents/"+incident+"/fire-station-alerts", fmt.Sprintf(
		`{"department_id":"%s","all":false,"service_point_ids":["%s"]}`, dept, stationA)), http.StatusOK)
	incidentRows := logRows(t, requireStatus(t, do(t, app, http.MethodGet, "/dispatch/logs?incident_id="+incident, ""), http.StatusOK))
	if len(incidentRows) != 1 || incidentRows[0]["action"] != "requested" || incidentRows[0]["fire_station_id"] != stationA || incidentRows[0]["fire_station_name"] != "Station A" || incidentRows[0]["unit_name"] != "Engine 4" {
		t.Fatalf("incident assign %#v", incidentRows)
	}
}

func TestIncidentIsNotAssignedToASecondFireStation(t *testing.T) {
	truncate(t)
	app := newApp(nil)
	dept := uuid.New().String()
	incident := uuid.New().String()
	first := dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/dispatch/service-points", fmt.Sprintf(
		`{"name":"Station A","department_id":"%s","radio_id":"A1","location":{"lat":12.97,"lng":77.59}}`, dept)), http.StatusCreated))
	second := dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/dispatch/service-points", fmt.Sprintf(
		`{"name":"Station B","department_id":"%s","radio_id":"B1","location":{"lat":12.98,"lng":77.60}}`, dept)), http.StatusCreated))

	requireStatus(t, do(t, app, http.MethodPost, "/dispatch/incidents/"+incident+"/fire-station-alerts", fmt.Sprintf(
		`{"department_id":"%s","all":false,"service_point_ids":["%s"]}`, dept, first)), http.StatusOK)
	same := requireStatus(t, do(t, app, http.MethodPost, "/dispatch/incidents/"+incident+"/fire-station-alerts", fmt.Sprintf(
		`{"department_id":"%s","all":false,"service_point_ids":["%s"]}`, dept, first)), http.StatusConflict)
	if same["error"] != "incident is already assigned to this fire station" {
		t.Fatalf("same station %#v", same["error"])
	}
	other := requireStatus(t, do(t, app, http.MethodPost, "/dispatch/incidents/"+incident+"/fire-station-alerts", fmt.Sprintf(
		`{"department_id":"%s","all":false,"service_point_ids":["%s"]}`, dept, second)), http.StatusConflict)
	if other["error"] != "incident is already assigned to another fire station" {
		t.Fatalf("other station %#v", other["error"])
	}
	rows := logRows(t, requireStatus(t, do(t, app, http.MethodGet, "/dispatch/logs?incident_id="+incident, ""), http.StatusOK))
	if len(rows) != 1 || rows[0]["fire_station_id"] != first || rows[0]["action"] != "incident_assigned" {
		t.Fatalf("log %#v", rows)
	}
}

func TestDispatchLogForEachUnit(t *testing.T) {
	truncate(t)
	app := newApp(nil)
	dept := uuid.New().String()
	incident := uuid.New().String()
	typeID := dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/dispatch/resource-types", fmt.Sprintf(
		`{"name":"Engine","department_id":"%s"}`, dept)), http.StatusCreated))
	station := dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/dispatch/service-points", fmt.Sprintf(
		`{"name":"Station A","department_id":"%s","radio_id":"A1","location":{"lat":12.97,"lng":77.59}}`, dept)), http.StatusCreated))
	makeUnit := func(name, unique, plate, chassis string) string {
		t.Helper()
		thingID := dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/registry/things", fmt.Sprintf(
			`{"name":"%s","type":"vehicle","department_id":"%s"}`, name, dept)), http.StatusCreated))
		return dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/dispatch/resources", fmt.Sprintf(
			`{"thing_id":"%s","resource_type_id":"%s","name":"%s","unique_id":"%s","plate_number":"%s","chassis_number":"%s"}`, thingID, typeID, name, unique, plate, chassis)), http.StatusCreated))
	}
	engine1 := makeUnit("Engine 1", "UNIT-1", "ENG-1", "CHS1")
	engine2 := makeUnit("Engine 2", "UNIT-2", "ENG-2", "CHS2")
	engine3 := makeUnit("Engine 3", "UNIT-3", "ENG-3", "CHS3")
	engine4 := makeUnit("Engine 4", "UNIT-4", "ENG-4", "CHS4")
	engine5 := makeUnit("Engine 5", "UNIT-5", "ENG-5", "CHS5")
	requireStatus(t, do(t, app, http.MethodPut, "/dispatch/service-points/"+station, fmt.Sprintf(
		`{"name":"Station A","department_id":"%s","location":{"lat":12.97,"lng":77.59},"resource_ids":["%s","%s","%s","%s","%s"]}`, dept, engine1, engine2, engine3, engine4, engine5)), http.StatusOK)

	requireStatus(t, do(t, app, http.MethodPost, "/dispatch/incidents/"+incident+"/fire-station-alerts", fmt.Sprintf(
		`{"department_id":"%s","all":false,"service_point_ids":["%s"],"user_name":"Call Agent"}`, dept, station)), http.StatusOK)

	requested := logRows(t, requireStatus(t, do(t, app, http.MethodGet, "/dispatch/logs?incident_id="+incident, ""), http.StatusOK))
	if len(requested) != 5 {
		t.Fatalf("requested %#v", requested)
	}
	for _, name := range []string{"Engine 1", "Engine 2", "Engine 3", "Engine 4", "Engine 5"} {
		row := findUnitAction(t, requested, name, "requested")
		if row["fire_station_name"] != "Station A" || row["source"] != "Dispatcher" || row["user_name"] != "Call Agent" {
			t.Fatalf("%s %#v", name, row)
		}
	}

	listed := logRows(t, requireStatus(t, do(t, app, http.MethodGet, "/dispatch/assignments?incident_id="+incident, ""), http.StatusOK))
	type offer struct{ id, role string }
	byUnit := map[string]offer{}
	for _, row := range listed {
		resourceID, _ := row["resource_id"].(string)
		id, _ := row["id"].(string)
		role, _ := row["role"].(string)
		byUnit[resourceID] = offer{id: id, role: role}
	}
	putStatus := func(resourceID, status, user string) {
		t.Helper()
		offer := byUnit[resourceID]
		requireStatus(t, do(t, app, http.MethodPut, "/dispatch/assignments/"+offer.id, fmt.Sprintf(
			`{"incident_id":"%s","resource_id":"%s","role":"%s","status":"%s","accepted_by_name":"%s"}`, incident, resourceID, offer.role, status, user)), http.StatusOK)
	}
	putStatus(engine1, "accepted", "Driver One")
	putStatus(engine1, "completed", "Driver One")
	putStatus(engine2, "rejected", "Driver Two")
	putStatus(engine4, "expired", "Call Agent")
	putStatus(engine5, "cancelled", "Call Agent")

	rows := logRows(t, requireStatus(t, do(t, app, http.MethodGet, "/dispatch/logs?incident_id="+incident, ""), http.StatusOK))
	want := []struct{ unit, action, user, source string }{
		{"Engine 1", "requested", "Call Agent", "Dispatcher"},
		{"Engine 1", "accepted", "Driver One", "Driver"},
		{"Engine 1", "completed", "Driver One", "Driver"},
		{"Engine 2", "requested", "Call Agent", "Dispatcher"},
		{"Engine 2", "rejected", "Driver Two", "Driver"},
		{"Engine 3", "requested", "Call Agent", "Dispatcher"},
		{"Engine 4", "requested", "Call Agent", "Dispatcher"},
		{"Engine 4", "expired", "Call Agent", "Dispatcher"},
		{"Engine 5", "requested", "Call Agent", "Dispatcher"},
		{"Engine 5", "cancelled", "Call Agent", "Dispatcher"},
	}
	if len(rows) != len(want) {
		t.Fatalf("rows = %d %#v", len(rows), rows)
	}
	for _, w := range want {
		row := findUnitAction(t, rows, w.unit, w.action)
		if row["user_name"] != w.user || row["source"] != w.source || row["fire_station_name"] != "Station A" || row["created_at"] == nil || row["created_at"] == "" {
			t.Fatalf("%s %s %#v", w.unit, w.action, row)
		}
	}
}

func findUnitAction(t *testing.T, rows []map[string]any, unit, action string) map[string]any {
	t.Helper()
	for _, row := range rows {
		if row["unit_name"] == unit && row["action"] == action {
			return row
		}
	}
	t.Fatalf("missing %s %s in %#v", unit, action, rows)
	return nil
}

func logRows(t *testing.T, body map[string]any) []map[string]any {
	t.Helper()
	raw, _ := body["data"].([]any)
	rows := make([]map[string]any, 0, len(raw))
	for _, row := range raw {
		item, _ := row.(map[string]any)
		rows = append(rows, item)
	}
	return rows
}

func hasLog(rows []map[string]any, action, stationID string) bool {
	return countLog(rows, action, stationID) > 0
}

func countLog(rows []map[string]any, action, stationID string) int {
	n := 0
	for _, row := range rows {
		if row["action"] == action && row["fire_station_id"] == stationID {
			n++
		}
	}
	return n
}
