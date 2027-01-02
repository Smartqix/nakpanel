package web

import (
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestWebsiteBackupActionReflectsSubscriptionCapacity(t *testing.T) {
	data, actions := domainDesignFixture()
	actions.CanUsePhase6 = true
	view := WorkspaceView{DetailID: 1, Tab: "backups", SupportCustomerID: 88}
	for _, tt := range []struct {
		name      string
		slots     int
		megabytes int
		policy    types.PlanOverusePolicy
		full      bool
	}{
		{"one slot left", 5, 4096, "", false},
		{"all slots used", 4, 4096, "", true},
		{"storage exhausted", 24, 1024, "", true},
		{"unlimited", -1, -1, "", false},
		{"soft count", 4, 4096, types.PlanOveruseNotify, false},
		{"soft count with hard storage", 4, 1024, types.PlanOveruseNormal, true},
		{"no slots", 0, 4096, "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sub := data.Subscriptions[0]
			sub.BackupsUsed, sub.BackupBytesUsed = 4, 1<<30
			sub.MaxBackups, sub.BackupStorageMB, sub.OverusePolicy = tt.slots, tt.megabytes, tt.policy
			html := renderDrawerComponent(t, domainBackups(auth.SessionUser{Role: auth.RoleClient}, data.Sites[0], sub, nil, nil, actions, view))
			if strings.Contains(html, `data-np-dialog-open="backup-create-dialog-1"`) == tt.full || strings.Contains(html, `action="/backups"`) == tt.full {
				t.Error("unexpected backup creation controls")
			}
			if strings.Contains(html, `href="/support/customers/88/subscriptions/20?tab=backups"`) != tt.full {
				t.Error("full allowance should lead to the scoped subscription backup manager")
			}
		})
	}
}

func TestWebsiteToolsPresentActionsInContext(t *testing.T) {
	data, actions := domainDesignFixture()
	sub := data.Subscriptions[0]
	user := auth.SessionUser{Role: auth.RoleClient}
	view := WorkspaceView{DetailID: 7, Tab: "hosting", SupportCustomerID: 88}
	html := renderDrawerComponent(t, routedSiteDetail(user, data, actions, view))
	if !strings.Contains(html, `href="/support/customers/88/sites/7?tab=ssl">Set up SSL/TLS`) {
		t.Error("inactive TLS needs a scoped next step")
	}
	data.Subscriptions[0].AllowTLS = false
	html = renderDrawerComponent(t, routedSiteDetail(user, data, actions, view))
	if !strings.Contains(html, "does not allow HTTPS changes") || strings.Contains(html, "Set up SSL/TLS") {
		t.Error("a denied redirect should not recommend an unavailable action")
	}

	item := data.Sites[0]
	data.SubscriptionServices.SitePolicies = []dashboard.SitePolicy{{SiteID: item.ID, EffectivePolicy: types.HostingPolicy{Permissions: types.HostingPermissionPolicy{Git: true, Staging: true}}}}
	html = renderDrawerComponent(t, domainStaging(item, sub, data, view))
	form, comparison := strings.Index(html, `action="/sites/1/staging"`), strings.Index(html, "data-np-compare")
	if form < 0 || comparison < form || !strings.Contains(html, `name="confirm_domain"`) || !strings.Contains(html, "data-np-confirm") {
		t.Error("staging transfer should precede optional image comparison and retain both confirmations")
	}
	html = renderDrawerComponent(t, gitWorkspace(item, sub, data, view))
	refresh, tabs := strings.Index(html, "data-git-refresh"), strings.Index(html, "data-git-tabs")
	if refresh < 0 || refresh > tabs || !strings.Contains(html, "Connect a repository") {
		t.Error("Git header action or empty-state onboarding missing")
	}
	data.SubscriptionServices.SitePolicies = nil
	html = renderDrawerComponent(t, gitWorkspace(item, sub, data, view))
	if strings.Contains(html, "data-git-refresh") {
		t.Error("refresh must stay hidden when Git policy is unavailable")
	}
}

func TestWebsiteBackupsPreserveHistoryOnInactiveSites(t *testing.T) {
	data, actions := domainDesignFixture()
	actions.CanUsePhase6 = true
	sub := data.Subscriptions[0]
	sub.MaxBackups, sub.BackupStorageMB = 24, 4096
	site := data.Sites[0]
	backups := []dashboard.Backup{{ID: 10, SiteID: site.ID, TargetName: site.Domain, Status: "active", ArchivePath: "fixture"}}
	render := func() string {
		return renderDrawerComponent(t, domainBackups(auth.SessionUser{Role: auth.RoleAdmin}, site, sub, backups, nil, actions, WorkspaceView{}))
	}
	if html := render(); !strings.Contains(html, `action="/backups"`) || !strings.Contains(html, `action="/restores"`) {
		t.Error("active site needs backup and restore actions")
	}
	for _, suspended := range []string{"website", "subscription"} {
		site.Status, sub.Status = "active", "active"
		if suspended == "website" {
			site.Status = "suspended"
		} else {
			sub.Status = "suspended"
		}
		html := render()
		if strings.Contains(html, `action="/backups"`) || strings.Contains(html, `action="/restores"`) || !strings.Contains(html, "require an active website and subscription") || !strings.Contains(html, "np-backup-row") {
			t.Errorf("suspended %s should show history and explain unavailable actions", suspended)
		}
	}
}
