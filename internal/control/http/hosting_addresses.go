package panelhttp

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/nakroteck/nakpanel/internal/types"
)

func (s *Server) handleHostingAddresses(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireDNSAdmin(w, r, true)
	if !ok {
		return
	}
	manager, ok := s.dnsTemplates.(interface {
		ChangeHostingAddress(context.Context, types.HostingAddressChange) error
	})
	if !ok {
		http.Error(w, "IP address management is unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid address request", 400)
		return
	}
	change := types.HostingAddressChange{Action: r.PostForm.Get("action"), IP: strings.TrimSpace(r.PostForm.Get("ip")), IPv6: strings.TrimSpace(r.PostForm.Get("ipv6"))}
	if change.Action == "assign" {
		switch change.IPv6 {
		case "":
			formFailure(w, r, "Choose a website IPv6 address or select IPv4 only")
			return
		case "none":
			change.IPv6 = ""
		}
	}
	for key, target := range map[string]*int64{"subscription_id": &change.SubscriptionID, "site_id": &change.SiteID, "expected_revision": &change.Revision} {
		if raw := r.PostForm.Get(key); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n < 0 {
				http.Error(w, "Invalid address assignment", 400)
				return
			}
			*target = n
		}
	}
	if err := manager.ChangeHostingAddress(r.Context(), change); err != nil {
		writeDNSError(w, r, "Could not update hosting addresses", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, change.SiteID, "dns.hosting_address_"+change.Action, "hosting_address", change.SiteID, map[string]any{"address": change.IP, "ipv6": change.IPv6, "subscription_id": change.SubscriptionID})
	http.Redirect(w, r, "/tools-settings/dns?notice=ip-saved#dns-addresses", http.StatusSeeOther)
}
