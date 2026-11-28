package app

import (
	"context"

	"ixpm/internal/models"
	"ixpm/internal/services/helpdesk"
)

// Helpdesk returns the configured helpdesk backend (config/helpdesk.php).
func (a *App) Helpdesk() helpdesk.Backend {
	if h, ok := a.services["helpdesk"].(helpdesk.Backend); ok {
		return h
	}
	var h helpdesk.Backend = helpdesk.None{}
	switch a.Config.Helpdesk.Backend {
	case "zendesk":
		if z, err := helpdesk.NewZendesk(a.Config.Helpdesk.Zendesk.Subdomain, a.Config.Helpdesk.Zendesk.Token, a.Config.Helpdesk.Zendesk.Email); err == nil {
			h = z
		} else {
			h = z
		}
	}
	a.services["helpdesk"] = h
	return h
}

// HelpdeskOrganisation models the mapping between a customer and its helpdesk
// organisation (external_id = customer id).
type HelpdeskOrganisation struct {
	HelpdeskID int64
	CustomerID int64
}

var _ = models.AuthPublic
var _ = context.Background
