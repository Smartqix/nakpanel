package provision

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/nakroteck/nakpanel/internal/certificates"
	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/site"
	"github.com/nakroteck/nakpanel/internal/types"
)

func (m *Manager) MailClientSettings(ctx context.Context, actor auth.SessionUser, subscriptionID int64) (types.MailClientProfile, error) {
	if subscriptionID <= 0 {
		return types.MailClientProfile{}, ErrForbidden
	}
	if err := m.canManageSubscription(ctx, actor, subscriptionID); err != nil {
		return types.MailClientProfile{}, err
	}
	store, ok := m.quotaStore.(interface {
		MailClientHostname(context.Context) (string, error)
	})
	if !ok || m.mailAgent == nil {
		return types.MailClientProfile{}, errors.New("mail connection settings unavailable")
	}
	hostname, err := store.MailClientHostname(ctx)
	if err != nil {
		return types.MailClientProfile{}, errors.New("mail connection settings unavailable")
	}
	hostname = strings.ToLower(strings.TrimSpace(hostname))
	if site.ValidateDomain(hostname) != nil || net.ParseIP(hostname) != nil {
		return types.MailClientProfile{}, errors.New("mail hostname is not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	status, err := m.mailAgent.MailStatus(ctx)
	if err != nil {
		return types.MailClientProfile{}, errors.New("mail service could not be checked")
	}
	profile := types.MailClientProfile{Hostname: hostname, CheckedAt: time.Now().UTC()}
	if status.State != "active" {
		return profile, nil
	}
	probe := m.mailClientProbe
	if probe == nil {
		probe = probeMailClientTLS
	}
	for _, endpoint := range []struct {
		port  int
		ready *bool
	}{{993, &profile.IMAPTLS}, {465, &profile.SMTPTLS}, {587, &profile.SMTPSTARTTLS}} {
		if slices.Contains(status.Listeners, endpoint.port) {
			*endpoint.ready = probe(ctx, hostname, endpoint.port) == nil
		}
	}
	return profile, nil
}

func probeMailClientTLS(ctx context.Context, hostname string, port int) error {
	if port != 993 && port != 465 && port != 587 {
		return errors.New("unsupported mail endpoint")
	}
	_, err := certificates.ProbeLocal(ctx, hostname, port)
	return err
}
