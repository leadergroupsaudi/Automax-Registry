package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/automax/registry/internal/caguar"
	"github.com/automax/registry/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestDeviceRegisterValidatesAndSendsToCaguar(t *testing.T) {
	dept := uuid.New()
	portal := &fakePortal{}
	things := &fakeCreator{id: uuid.New()}
	svc := NewDevicePortal(things, fakeLinker{}, fakeOwners{}, portal)

	_, err := svc.Register(context.Background(), DeviceRegistration{DepartmentID: dept})
	if fields := errFields(t, err); fields["name"] == "" || fields["unique_id"] == "" || fields["tracker_type"] == "" || fields["plate_number"] == "" || fields["chassis_number"] == "" {
		t.Fatalf("fields %#v", fields)
	}

	_, err = svc.Register(context.Background(), DeviceRegistration{
		Name: "Truck", UniqueID: "TESTGO123", DepartmentID: dept,
		TrackerType: "Vehicle", PlateNumber: "bad", ChassisNumber: "CHS-0001",
	})
	if errFields(t, err)["plate_number"] == "" {
		t.Fatal(err)
	}

	got, err := svc.Register(context.Background(), DeviceRegistration{
		Name: " Test Device Go ", UniqueIDCamel: "TESTGO123", DepartmentID: dept,
		TrackerTypeCamel: "Vehicle", PlateCamel: "abc-1234", ChassisCamel: "CHS-0001",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ThingID != things.id || got.UniqueID != "TESTGO123" || got.PlateNumber != "ABC-1234" || got.Name != "Test Device Go" {
		t.Fatalf("result %#v", got)
	}
	if portal.device.Name != "Test Device Go" || portal.device.UniqueID != "TESTGO123" || portal.device.PlateNumber != "ABC-1234" || portal.device.TrackerType != "Vehicle" || portal.device.Status != "" || portal.device.Category != "car" || portal.device.ChassisNumber != "CHS-0001" || portal.device.Product != caguar.ProductAutomax {
		t.Fatalf("caguar %#v", portal.device)
	}

	portal.err = &caguar.RemoteError{Status: 400, Body: `{"error":"chassis number already exists"}`}
	_, err = svc.Register(context.Background(), DeviceRegistration{
		Name: "Other", UniqueID: "OTHER1", DepartmentID: dept,
		TrackerType: "Vehicle", PlateNumber: "ABC-1234", ChassisNumber: "CHS-0001",
	})
	if errFields(t, err)["chassis_number"] != "chassis_number is already used in Caguar" {
		t.Fatalf("chassis %#v", err)
	}

	portal.err = &caguar.RemoteError{Status: 400, Body: `{"error":"A device with this name already exists","status":"DUPLICATE_DEVICE"}`}
	_, err = svc.Register(context.Background(), DeviceRegistration{
		Name: "Other", UniqueID: "OTHER1", DepartmentID: dept,
		TrackerType: "Vehicle", PlateNumber: "ABC-1234", ChassisNumber: "CHS-0001",
	})
	var se *Error
	if !errors.As(err, &se) || se.Kind != KindConflict || se.Message != "A device with this name already exists" {
		t.Fatalf("conflict %#v", err)
	}

	portal.err = &caguar.RemoteError{Status: 400, Body: `{"http_code":400,"error":"Failed to add the device. Please try again later.","status":"ADD_FAILED"}`}
	portal.devices = []caguar.Device{{
		Name: "Unit 2", UniqueID: "123456", PlateNumber: "KLS-2345", ChassisNumber: "8848417876",
	}}
	_, err = svc.Register(context.Background(), DeviceRegistration{
		Name: "testing", UniqueID: "123456", DepartmentID: dept,
		TrackerType: "Vehicle", PlateNumber: "ABC-4565", ChassisNumber: "12345",
	})
	if errFields(t, err)["unique_id"] != "unique_id is already used in Caguar" {
		t.Fatalf("taken unique id %#v", err)
	}

	portal.devices = []caguar.Device{{
		Name: "Other Truck", UniqueID: "OTHER-9", PlateNumber: "ZZZ-0001", ChassisNumber: "12345",
	}}
	_, err = svc.Register(context.Background(), DeviceRegistration{
		Name: "testing", UniqueID: "NEW-456", DepartmentID: dept,
		TrackerType: "Vehicle", PlateNumber: "ABC-4565", ChassisNumber: "12345",
	})
	if errFields(t, err)["chassis_number"] != "chassis_number is already used in Caguar" {
		t.Fatalf("taken chassis %#v", err)
	}

	portal.err = &caguar.RemoteError{Status: 500, Body: `{"error":"INTERNAL_ERROR"}`}
	_, err = svc.Register(context.Background(), DeviceRegistration{
		Name: "Other", UniqueID: "OTHER1", DepartmentID: dept,
		TrackerType: "Vehicle", PlateNumber: "ABC-1234", ChassisNumber: "CHS-0001",
	})
	if !errors.As(err, &se) || se.Kind != KindUpstream || se.Message != "INTERNAL_ERROR" {
		t.Fatalf("upstream %#v", err)
	}
}

func TestDeviceRegisterRejectsUniqueIDUsedByAnotherUnit(t *testing.T) {
	dept := uuid.New()
	svc := NewDevicePortal(&fakeCreator{id: uuid.New()}, fakeLinker{}, &recordingOwners{owners: 1}, &fakePortal{})
	_, err := svc.Register(context.Background(), DeviceRegistration{
		Name: "Truck", UniqueID: "UNIT-1", DepartmentID: dept,
		TrackerType: "Vehicle", PlateNumber: "ABC-1234", ChassisNumber: "CHS-0001",
	})
	var se *Error
	if !errors.As(err, &se) || se.Kind != KindConflict || se.Message != uniqueIDAlreadyOnUnit {
		t.Fatalf("duplicate unique id %#v", err)
	}
}

func TestDeviceUpdateUsesLinkedUniqueID(t *testing.T) {
	dept := uuid.New()
	thingID := uuid.New()
	refID := uuid.New()
	portal := &fakePortal{}
	things := &fakeCreator{id: thingID, dept: dept}
	owners := &recordingOwners{ref: &models.ThingExternalRef{
		ID: refID, ThingID: thingID, ExternalSystem: models.ExternalSystemTraccar, ExternalID: "OLD-1",
	}}
	svc := NewDevicePortal(things, fakeLinker{}, owners, portal)

	got, err := svc.Update(context.Background(), thingID, DeviceRegistration{
		Name: " Engine 12 ", UniqueID: "NEW-1", DepartmentID: dept,
		TrackerType: "gps", PlateNumber: "abc-1234", ChassisNumber: "CH-100",
		Phone: "+966500000000", Model: "Fire engine", Category: "truck",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ThingID != thingID || got.UniqueID != "NEW-1" || got.PlateNumber != "ABC-1234" || got.Name != "Engine 12" {
		t.Fatalf("result %#v", got)
	}
	if portal.lookup != "OLD-1" || portal.device.UniqueID != "NEW-1" || portal.device.Category != "truck" || portal.device.Phone != "+966500000000" {
		t.Fatalf("caguar lookup %q device %#v", portal.lookup, portal.device)
	}
	if owners.externalID != "NEW-1" {
		t.Fatalf("external id %q", owners.externalID)
	}
	if things.updated == nil || things.updated.Type != "vehicle" || !things.updated.IsTrackable || string(things.updated.Metadata) == "" {
		t.Fatalf("thing %#v", things.updated)
	}

	owners.owners = 1
	_, err = svc.Update(context.Background(), thingID, DeviceRegistration{
		Name: "Engine 12", UniqueID: "TAKEN", DepartmentID: dept,
		TrackerType: "gps", PlateNumber: "ABC-1234", ChassisNumber: "CH-100",
	})
	var se *Error
	if !errors.As(err, &se) || se.Kind != KindConflict {
		t.Fatalf("conflict %#v", err)
	}

	if _, err := NewDevicePortal(things, fakeLinker{}, owners, nil).Update(context.Background(), thingID, DeviceRegistration{
		Name: "Engine 12", UniqueID: "NEW-1", DepartmentID: dept,
		TrackerType: "gps", PlateNumber: "ABC-1234", ChassisNumber: "CH-100",
	}); err == nil {
		t.Fatal("expected unconfigured caguar")
	}

	missing := &recordingOwners{}
	_, err = NewDevicePortal(things, fakeLinker{}, missing, portal).Update(context.Background(), thingID, DeviceRegistration{
		Name: "Engine 12", UniqueID: "NEW-1", DepartmentID: dept,
		TrackerType: "gps", PlateNumber: "ABC-1234", ChassisNumber: "CH-100",
	})
	if !errors.As(err, &se) || se.Kind != KindNotFound {
		t.Fatalf("missing link %#v", err)
	}
}

func TestDriverRegisterRequiresNameAndUniqueID(t *testing.T) {
	svc := NewDriverPortal(&fakePortal{})
	_, err := svc.Register(context.Background(), DriverRegistration{})
	if fields := errFields(t, err); fields["name"] == "" || fields["unique_id"] == "" {
		t.Fatalf("fields %#v", fields)
	}
	if _, err := NewDriverPortal(nil).Register(context.Background(), DriverRegistration{Name: "A", UniqueID: "B"}); err == nil {
		t.Fatal("expected unconfigured caguar")
	}
	portal := &fakePortal{}
	got, err := NewDriverPortal(portal).Register(context.Background(), DriverRegistration{Name: " Test Driver Go ", UniqueIDCamel: "DRV001"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Test Driver Go" || got.UniqueID != "DRV001" || portal.driver.UniqueID != "DRV001" || portal.driver.Product != caguar.ProductAutomax {
		t.Fatalf("driver %#v portal %#v", got, portal.driver)
	}
}

func TestDriverRegisterStoresAndUpdatesName(t *testing.T) {
	portal := &fakePortal{}
	store := newMemDrivers()
	svc := NewDriverPortal(portal)
	svc.UseStore(store)
	created, err := svc.Register(context.Background(), DriverRegistration{Name: "Ali", UniqueID: "DRV-1"})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == uuid.Nil || store.rows[created.ID].Name != "Ali" || portal.driver.Product != caguar.ProductAutomax {
		t.Fatalf("created %#v stored %#v", created, store.rows[created.ID])
	}
	if _, err := svc.Register(context.Background(), DriverRegistration{Name: "Other", UniqueID: "DRV-1"}); err == nil {
		t.Fatal("expected duplicate unique id")
	}
	updated, err := svc.Update(context.Background(), created.ID, DriverNameUpdate{Name: "Ali Hassan"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.UniqueID != "DRV-1" || updated.Name != "Ali Hassan" || portal.lookup != "DRV-1" || portal.driver.Name != "Ali Hassan" || portal.driver.Product != caguar.ProductAutomax {
		t.Fatalf("updated %#v portal %#v lookup %s", updated, portal.driver, portal.lookup)
	}
	if store.rows[created.ID].Name != "Ali Hassan" {
		t.Fatalf("stored %#v", store.rows[created.ID])
	}
	byUnique, err := svc.UpdateByUniqueID(context.Background(), "DRV-1", DriverNameUpdate{Name: "Ali H"})
	if err != nil || byUnique.Name != "Ali H" || byUnique.UniqueID != "DRV-1" {
		t.Fatalf("by unique %#v err %v", byUnique, err)
	}
	if _, err := svc.UpdateByUniqueID(context.Background(), "missing", DriverNameUpdate{Name: "No"}); err == nil {
		t.Fatal("expected missing driver")
	}
}

func TestFindNearestServicePoints(t *testing.T) {
	near := uuid.New()
	far := uuid.New()
	repo := &stubPoints{rows: []models.NearestServicePoint{
		{ID: near, Name: "Near", DistanceMeters: 10},
		{ID: far, Name: "Far", DistanceMeters: 40},
	}}
	svc := NewServicePointService(repo)
	rows, err := svc.FindNearest(context.Background(), 12.97, 77.59, nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].ID != near || rows[0].DistanceMeters > rows[1].DistanceMeters {
		t.Fatalf("rows %#v", rows)
	}
	typeID := uuid.New()
	if _, err := svc.FindNearest(context.Background(), 12.97, 77.59, &typeID, 5); err != nil {
		t.Fatal(err)
	}
	if repo.typ == nil || *repo.typ != typeID || repo.limit != 5 {
		t.Fatalf("filter %#v limit %d", repo.typ, repo.limit)
	}
	if _, err := svc.FindNearest(context.Background(), 91, 0, nil, 1); errFields(t, err)["lat"] == "" {
		t.Fatal(err)
	}
}

type fakePortal struct {
	device  caguar.Device
	driver  caguar.Driver
	lookup  string
	err     error
	devices []caguar.Device
}

func (f *fakePortal) Devices(context.Context) ([]caguar.Device, error) {
	return f.devices, nil
}

func (f *fakePortal) RegisterDevice(_ context.Context, device caguar.Device) error {
	f.device = device
	return f.err
}

func (f *fakePortal) UpdateDevice(_ context.Context, currentUniqueID string, device caguar.Device) error {
	f.lookup = currentUniqueID
	f.device = device
	return f.err
}

func (f *fakePortal) DeleteDevice(_ context.Context, uniqueID string) error {
	f.lookup = uniqueID
	return f.err
}

func (f *fakePortal) RegisterDriver(_ context.Context, driver caguar.Driver) error {
	f.driver = driver
	return f.err
}

func (f *fakePortal) UpdateDriver(_ context.Context, currentUniqueID string, driver caguar.Driver) error {
	f.lookup = currentUniqueID
	f.driver = driver
	return f.err
}

func (f *fakePortal) DeleteDriver(_ context.Context, uniqueID string) error {
	f.lookup = uniqueID
	return f.err
}

type fakeCreator struct {
	id      uuid.UUID
	dept    uuid.UUID
	updated *models.ThingUpdateRequest
}

func (f *fakeCreator) Create(_ context.Context, req models.ThingCreateRequest) (*models.ThingResponse, error) {
	return &models.ThingResponse{ID: f.id, Name: req.Name, DepartmentID: req.DepartmentID}, nil
}

func (f *fakeCreator) Get(_ context.Context, id uuid.UUID) (*models.ThingResponse, error) {
	dept := f.dept
	if dept == uuid.Nil {
		dept = id
	}
	return &models.ThingResponse{ID: id, Type: "vehicle", IsTrackable: true, DepartmentID: dept}, nil
}

func (f *fakeCreator) Update(_ context.Context, id uuid.UUID, req models.ThingUpdateRequest) (*models.ThingResponse, error) {
	f.updated = &req
	return &models.ThingResponse{ID: id, Name: req.Name, Type: req.Type, IsTrackable: req.IsTrackable, DepartmentID: req.DepartmentID, Metadata: req.Metadata}, nil
}

type fakeLinker struct{}

func (fakeLinker) Upsert(context.Context, uuid.UUID, models.ExternalRefRequest) (*models.ThingExternalRef, bool, error) {
	return &models.ThingExternalRef{}, true, nil
}

type fakeOwners struct{}

func (fakeOwners) CountOtherOwners(context.Context, string, string, uuid.UUID) (int64, error) {
	return 0, nil
}

func (fakeOwners) FindByThingSystem(context.Context, uuid.UUID, string) (*models.ThingExternalRef, error) {
	return nil, gorm.ErrRecordNotFound
}

func (fakeOwners) UpdateExternalID(context.Context, uuid.UUID, string, time.Time) error {
	return nil
}

func (fakeOwners) Delete(context.Context, uuid.UUID) error { return nil }

type recordingOwners struct {
	ref        *models.ThingExternalRef
	externalID string
	owners     int64
}

func (f *recordingOwners) CountOtherOwners(context.Context, string, string, uuid.UUID) (int64, error) {
	return f.owners, nil
}

func (f *recordingOwners) FindByThingSystem(context.Context, uuid.UUID, string) (*models.ThingExternalRef, error) {
	if f.ref == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return f.ref, nil
}

func (f *recordingOwners) UpdateExternalID(_ context.Context, _ uuid.UUID, externalID string, _ time.Time) error {
	f.externalID = externalID
	return nil
}

func (f *recordingOwners) Delete(context.Context, uuid.UUID) error { return nil }

type stubPoints struct {
	rows  []models.NearestServicePoint
	typ   *uuid.UUID
	limit int
}

func (s *stubPoints) Nearest(_ context.Context, _, _ float64, resourceTypeID *uuid.UUID, limit int) ([]models.NearestServicePoint, error) {
	s.typ = resourceTypeID
	s.limit = limit
	return s.rows, nil
}

func (s *stubPoints) Create(context.Context, *models.ServicePoint) error { return nil }
func (s *stubPoints) Update(context.Context, *models.ServicePoint) error { return nil }
func (s *stubPoints) Delete(context.Context, uuid.UUID) error            { return nil }
func (s *stubPoints) FindByID(context.Context, uuid.UUID) (*models.ServicePoint, error) {
	return nil, nil
}
func (s *stubPoints) List(context.Context, models.ServicePointListFilter) ([]models.ServicePoint, int64, error) {
	return nil, 0, nil
}
func (s *stubPoints) AssignResources(context.Context, uuid.UUID, []uuid.UUID) error { return nil }
func (s *stubPoints) Exists(context.Context, uuid.UUID) (bool, error)               { return false, nil }
func (s *stubPoints) ResourceCount(context.Context, uuid.UUID) (int64, error) {
	return 0, nil
}

type memDrivers struct {
	rows map[uuid.UUID]*models.Driver
}

func newMemDrivers() *memDrivers {
	return &memDrivers{rows: map[uuid.UUID]*models.Driver{}}
}

func (m *memDrivers) Create(_ context.Context, row *models.Driver) error {
	if row.ID == uuid.Nil {
		row.ID = uuid.New()
	}
	for _, existing := range m.rows {
		if existing.UniqueID == row.UniqueID {
			return errors.New("duplicate unique id")
		}
	}
	copied := *row
	m.rows[row.ID] = &copied
	return nil
}

func (m *memDrivers) Update(_ context.Context, row *models.Driver) error {
	if _, ok := m.rows[row.ID]; !ok {
		return gorm.ErrRecordNotFound
	}
	copied := *row
	m.rows[row.ID] = &copied
	return nil
}

func (m *memDrivers) Delete(_ context.Context, id uuid.UUID) error {
	if _, ok := m.rows[id]; !ok {
		return gorm.ErrRecordNotFound
	}
	delete(m.rows, id)
	return nil
}

func (m *memDrivers) FindByID(_ context.Context, id uuid.UUID) (*models.Driver, error) {
	row, ok := m.rows[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	copied := *row
	return &copied, nil
}

func (m *memDrivers) FindByUniqueID(_ context.Context, uniqueID string) (*models.Driver, error) {
	for _, row := range m.rows {
		if row.UniqueID == uniqueID {
			copied := *row
			return &copied, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (m *memDrivers) List(context.Context) ([]models.Driver, error) {
	out := make([]models.Driver, 0, len(m.rows))
	for _, row := range m.rows {
		out = append(out, *row)
	}
	return out, nil
}

func errFields(t *testing.T, err error) map[string]string {
	t.Helper()
	var se *Error
	if !errors.As(err, &se) {
		t.Fatalf("err %#v", err)
	}
	return se.Fields
}
