package services

import (
	"testing"

	"github.com/automax/registry/internal/models"
)

func TestDispatchLogSource(t *testing.T) {
	offered := models.DispatchOffered
	accepted := models.DispatchAccepted
	completed := models.DispatchCompleted
	rejected := models.DispatchRejected
	cases := []struct {
		action string
		to     *string
		want   string
	}{
		{models.DispatchLogCreated, &offered, models.DispatchSourceDispatcher},
		{models.DispatchLogStatusChanged, &accepted, models.DispatchSourceDriver},
		{models.DispatchLogStatusChanged, &completed, models.DispatchSourceDriver},
		{models.DispatchLogStatusChanged, &rejected, models.DispatchSourceDriver},
		{models.DispatchLogUpdated, &accepted, models.DispatchSourceDispatcher},
		{models.DispatchLogDeleted, nil, models.DispatchSourceDispatcher},
		{models.DispatchLogIncidentAssigned, nil, models.DispatchSourceDispatcher},
	}
	for _, tc := range cases {
		if got := dispatchLogSource(tc.action, tc.to); got != tc.want {
			t.Fatalf("%s to %v = %s", tc.action, tc.to, got)
		}
	}
}

func TestFinishLogUsesAcceptorWhenUserIsEmpty(t *testing.T) {
	name := "Amina Noor"
	accepted := models.DispatchAccepted
	item := finishLog(models.DispatchLogResponse{
		Action:         "accepted",
		ToStatus:       &accepted,
		AcceptedByName: &name,
	})
	if item.UserName == nil || *item.UserName != name {
		t.Fatalf("user %#v", item.UserName)
	}
	if item.Source == nil || *item.Source != models.DispatchSourceDriver {
		t.Fatalf("source %#v", item.Source)
	}
}

func TestFinishLogKeepsStoredUserAndSource(t *testing.T) {
	user := "Call Agent"
	source := models.DispatchSourceDispatcher
	item := finishLog(models.DispatchLogResponse{
		Action:   "requested",
		UserName: &user,
		Source:   &source,
	})
	if item.UserName == nil || *item.UserName != user || item.Source == nil || *item.Source != source {
		t.Fatalf("%#v", item)
	}
}
