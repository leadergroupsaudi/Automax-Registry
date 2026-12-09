package handlers

import (
	"context"
	"strings"
	"time"

	"github.com/automax/registry/internal/caguar"
	"github.com/automax/registry/internal/repository"
	"github.com/automax/registry/internal/services"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"gorm.io/gorm"
)

func NewApp(db *gorm.DB, pub services.Publisher, health HealthTargets, allowOrigins string, nearest *services.NearestService, portal *caguar.Client) *fiber.App {
	things := repository.NewThingRepository(db)
	channels := repository.NewChannelRepository(db)
	groups := repository.NewGroupRepository(db)

	app := fiber.New(fiber.Config{
		DisableStartupMessage: true,
		ErrorHandler:          apiErrorHandler,
	})
	app.Use(recover.New())
	app.Use(logger.New(logger.Config{
		Format: "${time} ${status} ${method} ${path} ${latency}\n",
	}))
	app.Use(cors.New(cors.Config{AllowOrigins: origins(allowOrigins)}))

	if health.DB == nil {
		health.DB = db
	}
	app.Get("/health", health.handle)

	refs := repository.NewExternalRefRepository(db)
	refSvc := services.NewExternalRefService(refs, things)
	thingSvc := services.NewThingService(things, groups, pub)
	thingHandler := NewThingHandler(thingSvc)
	channelHandler := NewChannelHandler(services.NewChannelService(channels))
	aclHandler := NewACLHandler(services.NewACLService(repository.NewACLRepository(db), channels, things))
	groupHandler := NewGroupHandler(services.NewGroupService(groups))
	credentialHandler := NewCredentialHandler(services.NewCredentialService(things, repository.NewCredentialRepository(db)))
	externalRefHandler := NewExternalRefHandler(refSvc)
	var portalAPI services.Portal
	if portal != nil {
		portalAPI = portal
	}
	devicePortal := services.NewDevicePortal(thingSvc, refSvc, refs, portalAPI)
	deviceHandler := NewDevicePortalHandler(devicePortal)
	driverStore := repository.NewDriverRepository(db)
	driverPortal := services.NewDriverPortal(portalAPI)
	driverPortal.UseStore(driverStore)
	driverHandler := NewDriverPortalHandler(driverPortal)

	resourceTypes := repository.NewResourceTypeRepository(db)
	servicePoints := repository.NewServicePointRepository(db)
	shifts := repository.NewShiftRepository(db)
	resources := repository.NewResourceRepository(db)
	assignments := repository.NewAssignmentRepository(db)
	resourceTypeSvc := services.NewResourceTypeService(resourceTypes)
	resourceTypeSvc.UsePublisher(pub)
	servicePointSvc := services.NewServicePointService(servicePoints)
	servicePointSvc.UsePublisher(pub)
	resourceTypeHandler := NewResourceTypeHandler(resourceTypeSvc)
	servicePointHandler := NewServicePointHandler(servicePointSvc)
	shiftHandler := NewShiftHandler(services.NewShiftService(shifts))
	resourceSvc := services.NewResourceService(resources, things, resourceTypes, servicePoints)
	resourceSvc.UsePublisher(pub)
	resourceSvc.UseDevicePortal(devicePortal)
	outbox := repository.NewCaguarSyncRepository(db)
	resourceSvc.UseCaguarOutbox(outbox)
	if portal != nil {
		sync := services.NewCaguarSync(portal, refs, things)
		sync.UseResources(resources)
		sync.UseOutbox(outbox)
		sync.UseWriter(portal)
		sync.UseDrivers(driverStore)
		resourceSvc.UseCaguarSync(sync)
		go func() {
			ticker := time.NewTicker(15 * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				sync.Refresh(context.Background())
			}
		}()
	}
	assignmentSvc := services.NewAssignmentService(assignments, resources, shifts)
	dispatchAssignments := repository.NewDispatchAssignmentRepository(db)
	dispatchLogs := repository.NewDispatchLogRepository(db)
	dispatchAssignmentSvc := services.NewDispatchAssignmentService(dispatchAssignments, resources)
	dispatchAssignmentSvc.UseLogs(dispatchLogs)
	if nearest != nil {
		resourceSvc.UseStateCache(nearest)
		assignmentSvc.UseDutyCache(nearest)
		dispatchAssignmentSvc.UseStateCache(nearest)
	}
	resourceHandler := NewResourceHandler(resourceSvc)
	assignmentHandler := NewAssignmentHandler(assignmentSvc)
	dispatchAssignmentHandler := NewDispatchAssignmentHandler(dispatchAssignmentSvc)
	fireStationAlerts := repository.NewFireStationAlertRepository(db)
	fireStationAlertSvc := services.NewFireStationAlertService(servicePoints, fireStationAlerts)
	fireStationAlertSvc.UseResources(resources)
	fireStationAlertHandler := NewFireStationAlertHandler(fireStationAlertSvc)
	dispatchLogSvc := services.NewDispatchLogService(dispatchLogs)
	dispatchLogSvc.UseFireStations(fireStationAlerts, resources)
	servicePointSvc.UseResources(resources)
	servicePointSvc.UseDispatchLog(dispatchLogSvc)
	resourceSvc.UseDispatchLog(dispatchLogSvc)
	fireStationAlertSvc.UseDispatchLog(dispatchLogSvc)
	fireStationAlertSvc.UseAssignments(dispatchAssignmentSvc)
	var nearestHandler *NearestHandler
	if nearest != nil {
		nearestHandler = NewNearestHandler(nearest)
	}

	registry := app.Group("/registry")

	registry.Get("/things", thingHandler.List)
	registry.Get("/things/:id", thingHandler.Get)
	registry.Post("/things", thingHandler.Create)
	registry.Put("/things/:id", thingHandler.Update)
	registry.Delete("/things/:id", thingHandler.Delete)
	registry.Post("/things/:id/external-refs", externalRefHandler.Upsert)
	registry.Post("/devices", deviceHandler.Register)
	registry.Put("/devices/:id", deviceHandler.Update)
	registry.Get("/drivers", driverHandler.List)
	registry.Post("/drivers", driverHandler.Register)
	registry.Put("/drivers/unique/:unique_id", driverHandler.UpdateByUniqueID)
	registry.Delete("/drivers/unique/:unique_id", driverHandler.DeleteByUniqueID)
	registry.Put("/drivers/:id", driverHandler.Update)
	registry.Get("/things/:id/credentials", credentialHandler.List)
	registry.Post("/things/:id/credentials", credentialHandler.Issue)
	registry.Delete("/things/:id/credentials/:credentialId", credentialHandler.Revoke)

	registry.Get("/channels", channelHandler.List)
	registry.Post("/channels", channelHandler.Create)
	registry.Get("/channels/:id", channelHandler.Get)
	registry.Put("/channels/:id", channelHandler.Update)
	registry.Delete("/channels/:id", channelHandler.Delete)
	registry.Get("/channels/:id/acl", aclHandler.List)
	registry.Post("/channels/:id/acl", aclHandler.Create)
	registry.Put("/channels/:id/acl/:aclId", aclHandler.Update)
	registry.Delete("/channels/:id/acl/:aclId", aclHandler.Delete)

	registry.Get("/groups", groupHandler.List)
	registry.Get("/groups/:id", groupHandler.Get)
	registry.Post("/groups", groupHandler.Create)
	registry.Put("/groups/:id", groupHandler.Update)
	registry.Delete("/groups/:id", groupHandler.Delete)

	dispatch := app.Group("/dispatch")
	icons := NewIconHandler(db)
	dispatch.Post("/icons", icons.Create)
	dispatch.Get("/icons/:id", icons.Get)
	dispatch.Get("/resource-types", resourceTypeHandler.List)
	dispatch.Post("/resource-types", resourceTypeHandler.Create)
	dispatch.Get("/resource-types/:id", resourceTypeHandler.Get)
	dispatch.Put("/resource-types/:id", resourceTypeHandler.Update)
	dispatch.Delete("/resource-types/:id", resourceTypeHandler.Delete)

	dispatch.Get("/resources", resourceHandler.List)
	dispatch.Post("/resources", resourceHandler.Create)
	dispatch.Post("/resources/drivers", resourceHandler.Drivers)
	dispatch.Post("/resources/incidents", resourceHandler.Incidents)
	if nearestHandler != nil {
		dispatch.Get("/resources/nearest", nearestHandler.Find)
	}
	dispatch.Get("/resources/unique/:unique_id", resourceHandler.GetByUniqueID)
	dispatch.Get("/resources/:id", resourceHandler.Get)
	dispatch.Put("/resources/:id", resourceHandler.Update)
	dispatch.Patch("/resources/:id/incident", resourceHandler.SetIncident)
	dispatch.Delete("/resources/:id", resourceHandler.Delete)

	dispatch.Post("/fire-station-alerts", fireStationAlertHandler.AlertSelection)
	dispatch.Post("/incidents/:incident_id/fire-station-alerts", fireStationAlertHandler.Alert)
	dispatch.Get("/incidents/:incident_id/fire-station-alerts", fireStationAlertHandler.List)

	dispatch.Get("/service-points", servicePointHandler.List)
	dispatch.Post("/service-points", servicePointHandler.Create)
	dispatch.Get("/service-points/nearest", servicePointHandler.Nearest)
	dispatch.Get("/service-points/:id", servicePointHandler.Get)
	dispatch.Put("/service-points/:id", servicePointHandler.Update)
	dispatch.Delete("/service-points/:id", servicePointHandler.Delete)

	dispatch.Get("/shifts", shiftHandler.List)
	dispatch.Post("/shifts", shiftHandler.Create)
	dispatch.Get("/shifts/:id", shiftHandler.Get)
	dispatch.Put("/shifts/:id", shiftHandler.Update)
	dispatch.Delete("/shifts/:id", shiftHandler.Delete)

	dispatch.Get("/resource-shift-assignments", assignmentHandler.List)
	dispatch.Post("/resource-shift-assignments", assignmentHandler.Create)
	dispatch.Get("/resource-shift-assignments/:id", assignmentHandler.Get)
	dispatch.Put("/resource-shift-assignments/:id", assignmentHandler.Update)
	dispatch.Delete("/resource-shift-assignments/:id", assignmentHandler.Delete)

	dispatch.Get("/logs", NewDispatchLogHandler(dispatchLogSvc).List)
	dispatch.Post("/incidents/accepted-drivers", NewAcceptedDriverHandler(services.NewAcceptedDriverService(dispatchLogs, driverStore, resources)).List)
	dispatch.Get("/assignments", dispatchAssignmentHandler.List)
	dispatch.Post("/assignments", dispatchAssignmentHandler.Create)
	dispatch.Get("/assignments/:id", dispatchAssignmentHandler.Get)
	dispatch.Put("/assignments/:id", dispatchAssignmentHandler.Update)
	dispatch.Delete("/assignments/:id", dispatchAssignmentHandler.Delete)

	return app
}

func origins(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "*"
	}
	return raw
}
