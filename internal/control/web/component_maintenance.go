package web

import (
	"time"

	"github.com/nakroteck/nakpanel/internal/types"
)

type ComponentMaintenance struct {
	State, Tone, Guidance, LastRefresh string
	Security, Standard, Held, PHP      int
	Reboot                             bool
}

func NewComponentMaintenance(state types.UpdateState, now time.Time, err error) *ComponentMaintenance {
	if err != nil || state.LastError != "" || state.CheckedAt.IsZero() {
		return &ComponentMaintenance{State: "Unavailable", Tone: "fail", Guidance: "Check the Nakpanel agent and retry. No reliable package inventory was returned."}
	}
	m := &ComponentMaintenance{
		Security: state.SecurityCount, Standard: state.NormalCount, Reboot: state.RebootRequired,
		LastRefresh: displayFallback(formatTime(state.LastRefreshAt), "Unknown"),
	}
	for _, pkg := range state.Packages {
		if pkg.Maintenance != "" {
			m.PHP++
		} else if pkg.Held {
			m.Held++
		}
	}
	age := now.Sub(state.LastRefreshAt)
	switch {
	case state.LastRefreshAt.IsZero() || age < 0 || age > 24*time.Hour:
		m.State, m.Tone = "Check repository data", "pend"
		m.Guidance = "The package index is older than 24 hours or its date is unreliable. Verify the server clock and refresh the signed APT lists on the host before installing."
	case m.Security > 0:
		m.State, m.Tone = "Security updates", "pend"
		m.Guidance = "Review security updates first. Confirm a recoverable backup and simulate the changes before installation."
	case m.Standard > 0 || m.Held > 0:
		m.State, m.Tone = "Review updates", "pend"
		m.Guidance = "Review candidate versions and simulate the changes before installation. Keep held packages on hold."
	case m.PHP > 0:
		m.State, m.Tone = "PHP review", "pend"
		m.Guidance = "Hosting PHP packages require a separate runtime review. Existing sites keep their current version."
	case m.Reboot:
		m.State, m.Tone = "Restart required", "pend"
		m.Guidance = "Schedule a maintenance window and confirm recovery access before restarting."
	default:
		m.State, m.Tone = "No updates reported", "ok"
		m.Guidance = "The signed APT inventory reported no package upgrades. Check separately managed tools against their verified releases."
	}
	return m
}
