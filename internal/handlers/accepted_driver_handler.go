package handlers

import (
	"strings"

	"github.com/automax/registry/internal/services"
	"github.com/automax/registry/pkg/utils"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

type AcceptedDriverHandler struct {
	svc *services.AcceptedDriverService
}

func NewAcceptedDriverHandler(svc *services.AcceptedDriverService) *AcceptedDriverHandler {
	return &AcceptedDriverHandler{svc: svc}
}

func (h *AcceptedDriverHandler) List(c *fiber.Ctx) error {
	var req struct {
		IncidentIDs []string `json:"incident_ids"`
	}
	if err := c.BodyParser(&req); err != nil {
		return badJSON(c)
	}
	ids := make([]uuid.UUID, 0, len(req.IncidentIDs))
	for _, raw := range req.IncidentIDs {
		id, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil {
			return utils.ErrorResponse(c, fiber.StatusBadRequest, "incident id must be a UUID")
		}
		ids = append(ids, id)
	}
	rows, err := h.svc.List(c.UserContext(), ids)
	if err != nil {
		return writeServiceErr(c, err)
	}
	return utils.SuccessResponse(c, fiber.StatusOK, "accepted drivers retrieved", rows)
}
