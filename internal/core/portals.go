package core

import (
	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/portal"
)

// PortalPanel is an app's portal permissions.
type PortalPanel struct {
	// Error: the permission store could not be read; the rows are absent.
	Error string      `json:"error,omitempty"`
	Rows  []PortalRow `json:"rows,omitempty"`
}

// PortalRow is one portal with the app's state.
type PortalRow struct {
	portal.Portal
	State portal.State `json:"state"`
}

func (p *Parkland) portalPanel(appID string) *PortalPanel {
	if p.portals == nil {
		return &PortalPanel{Error: p.portalErr.Error()}
	}
	all, err := p.portals.All()
	if err != nil {
		return &PortalPanel{Error: err.Error()}
	}
	panel := &PortalPanel{}
	for i, st := range portal.StatesOf(all, appID) {
		panel.Rows = append(panel.Rows, PortalRow{Portal: portal.Portals[i], State: st})
	}
	return panel
}

// SetPortal stores one portal value (portal.Yes, No or Unset) for an app
// and returns the panel read back.
func (p *Parkland) SetPortal(key, portalID, value string) (*PortalPanel, error) {
	a, err := p.find(key)
	if err != nil {
		return nil, err
	}
	if p.portals == nil {
		return nil, p.portalErr
	}
	if err := p.portals.Set(a.ID, portalID, value); err != nil {
		return p.portalPanel(a.ID), err
	}
	return p.portalPanel(a.ID), nil
}

// RunningKnown reports whether other apps' running instances can be seen.
// Inside a sandbox $XDG_RUNTIME_DIR/.flatpak is flatpak's link to the
// sandbox's own instance directory, and the host's cannot be mounted
// there, so there they cannot.
func (p *Parkland) RunningKnown() bool { return !p.env.InSandbox }

func (p *Parkland) runningApps() (map[string]bool, []installs.Problem) {
	if !p.RunningKnown() {
		return map[string]bool{}, nil
	}
	return installs.RunningApps(p.env)
}
