package integration

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

func TestAcceptedDrivers(t *testing.T) {
	truncate(t)
	app := newApp(nil)
	dept := uuid.New().String()
	typeID := dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/dispatch/resource-types", fmt.Sprintf(
		`{"name":"Engine","department_id":"%s"}`, dept)), http.StatusCreated))

	newUnit := func(name, unique, driver string) string {
		t.Helper()
		thingID := dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/registry/things", fmt.Sprintf(
			`{"name":"%s","type":"vehicle","department_id":"%s"}`, name, dept)), http.StatusCreated))
		body := fmt.Sprintf(
			`{"thing_id":"%s","resource_type_id":"%s","name":"%s","unique_id":"%s","plate_number":"%s","chassis_number":"%s"`,
			thingID, typeID, name, unique, unique, unique)
		if driver != "" {
			body += fmt.Sprintf(`,"driver_user_id":"%s"`, driver)
		}
		body += "}"
		return dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/dispatch/resources", body), http.StatusCreated))
	}
	accept := func(incident, resource, role, name string) {
		t.Helper()
		id := dataID(t, requireStatus(t, do(t, app, http.MethodPost, "/dispatch/assignments", fmt.Sprintf(
			`{"incident_id":"%s","resource_id":"%s","role":"%s","status":"offered"}`, incident, resource, role)), http.StatusCreated))
		extra := ""
		if name != "" {
			extra = fmt.Sprintf(`,"accepted_by_name":"%s"`, name)
		}
		requireStatus(t, do(t, app, http.MethodPut, "/dispatch/assignments/"+id, fmt.Sprintf(
			`{"incident_id":"%s","resource_id":"%s","role":"%s","status":"accepted"%s}`, incident, resource, role, extra)), http.StatusOK)
	}

	unitDriver := uuid.New().String()
	requireStatus(t, do(t, app, http.MethodPost, "/registry/drivers", fmt.Sprintf(
		`{"name":"Khalid Noor","unique_id":"%s"}`, unitDriver)), http.StatusCreated)

	driverUnit := newUnit("Engine 12", "UNIT-12", unitDriver)
	namedUnit := newUnit("Engine 4", "UNIT-4", "")
	offeredUnit := newUnit("Engine 3", "UNIT-3", "")
	supportUnit := newUnit("Engine 5", "UNIT-5", "")
	masterUnit := newUnit("Engine 6", "UNIT-6", "")

	acceptedIncident := uuid.New().String()
	namedIncident := uuid.New().String()
	offeredIncident := uuid.New().String()
	masterIncident := uuid.New().String()

	accept(acceptedIncident, driverUnit, "master", "")
	accept(namedIncident, namedUnit, "master", "Amina Noor")
	requireStatus(t, do(t, app, http.MethodPost, "/dispatch/assignments", fmt.Sprintf(
		`{"incident_id":"%s","resource_id":"%s","role":"master","status":"offered"}`, offeredIncident, offeredUnit)), http.StatusCreated)
	accept(masterIncident, supportUnit, "supporting", "Support Crew")
	accept(masterIncident, masterUnit, "master", "Master Driver")

	listed := requireStatus(t, do(t, app, http.MethodPost, "/dispatch/incidents/accepted-drivers", fmt.Sprintf(
		`{"incident_ids":["%s","%s","%s","%s"]}`, acceptedIncident, namedIncident, offeredIncident, masterIncident)), http.StatusOK)
	got := map[string]map[string]any{}
	for _, row := range logRows(t, listed) {
		id, _ := row["incident_id"].(string)
		got[id] = row
	}
	if row := got[acceptedIncident]; row["driver_name"] != "Khalid Noor" || row["driver_user_id"] != unitDriver {
		t.Fatalf("unit driver %#v", row)
	}
	if row := got[namedIncident]; row["driver_name"] != "Amina Noor" {
		t.Fatalf("accepted name %#v", row)
	}
	if _, ok := got[offeredIncident]; ok {
		t.Fatalf("offered incident should be absent %#v", got[offeredIncident])
	}
	if row := got[masterIncident]; row["driver_name"] != "Master Driver" {
		t.Fatalf("master driver %#v", row)
	}

	requireStatus(t, do(t, app, http.MethodPost, "/dispatch/incidents/accepted-drivers", `{"incident_ids":["not-a-uuid"]}`), http.StatusBadRequest)
	empty := requireStatus(t, do(t, app, http.MethodPost, "/dispatch/incidents/accepted-drivers", `{"incident_ids":[]}`), http.StatusOK)
	if rows := logRows(t, empty); len(rows) != 0 {
		t.Fatalf("empty %#v", rows)
	}
}
