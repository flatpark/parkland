package core

import (
	"github.com/flatpark/manager/internal/installs"
	"github.com/flatpark/manager/internal/portal"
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

func (m *Manager) portalPanel(appID string) *PortalPanel {
	if m.portals == nil {
		return &PortalPanel{Error: m.portalErr.Error()}
	}
	all, err := m.portals.All()
	if err != nil {
		return &PortalPanel{Error: err.Error()}
	}
	p := &PortalPanel{}
	for i, st := range portal.StatesOf(all, appID) {
		p.Rows = append(p.Rows, PortalRow{Portal: portal.Portals[i], State: st})
	}
	return p
}

// SetPortal stores one portal value (portal.Yes, No or Unset) for an app
// and returns the panel read back.
func (m *Manager) SetPortal(key, portalID, value string) (*PortalPanel, error) {
	a, err := m.find(key)
	if err != nil {
		return nil, err
	}
	if m.portals == nil {
		return nil, m.portalErr
	}
	if err := m.portals.Set(a.ID, portalID, value); err != nil {
		return m.portalPanel(a.ID), err
	}
	return m.portalPanel(a.ID), nil
}

// RunningKnown reports whether other apps' running instances can be seen.
// Inside a sandbox $XDG_RUNTIME_DIR/.flatpak is flatpak's link to the
// sandbox's own instance directory, and the host's cannot be mounted
// there, so there they cannot.
func (m *Manager) RunningKnown() bool { return !m.env.InSandbox }

func (m *Manager) runningApps() (map[string]bool, []installs.Problem) {
	if !m.RunningKnown() {
		return map[string]bool{}, nil
	}
	return installs.RunningApps(m.env)
}
