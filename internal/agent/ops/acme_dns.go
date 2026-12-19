package ops

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/nakroteck/nakpanel/internal/site"
	"github.com/nakroteck/nakpanel/internal/types"
	"golang.org/x/crypto/acme"
)

const dnsChallengeDir = "/etc/nakpanel/dns01"

// The operator delegates _acme-challenge to a separate, dynamic primary.
// No address, secret, path or update command comes from a tenant.
func challengeEnrollment(req types.IssueCertReq) (string, error) {
	if req.SiteID <= 0 {
		return "", nil
	}
	if err := site.ValidateDomain(req.Domain); err != nil {
		return "", err
	}
	key := filepath.Join(dnsChallengeDir, fmt.Sprintf("%d-%s.key", req.SiteID, req.Domain))
	for _, path := range []string{dnsChallengeDir, key} {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return "", nil
		}
		if err != nil {
			return "", errors.New("cannot read DNS challenge enrollment")
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != 0 || info.Mode().Perm()&0077 != 0 || (path == key && (!info.Mode().IsRegular() || st.Nlink != 1)) || (path == dnsChallengeDir && !info.IsDir()) {
			return "", errors.New("DNS challenge enrollment must be private and root-owned")
		}
	}
	if !req.WildcardAllowed {
		return "", errors.New("wildcard enrollment requires an active primary zone, an eligible service plan and exclusive subdomain ownership")
	}
	return key, nil
}

func (c *realACMEProtocolClient) DNS01ChallengeRecord(token string) (string, error) {
	return c.client.DNS01ChallengeRecord(token)
}

type dnsUpdate func(context.Context, string, string, string, bool) error
type dnsWait func(context.Context, string, string) error

func completeDNSAuthorization(ctx context.Context, client ACMEProtocolClient, req ACMEIssueRequest, url string, update dnsUpdate, wait dnsWait) (err error) {
	auth, err := client.GetAuthorization(ctx, url)
	if err != nil {
		return fmt.Errorf("read DNS authorization: %w", err)
	}
	if auth == nil || auth.Identifier.Type != "dns" || auth.Identifier.Value != req.Domain || site.ValidateDomain(req.Domain) != nil || req.DNSKey == "" {
		return errors.New("unexpected DNS authorization identifier")
	}
	if auth.Status == acme.StatusValid {
		return nil
	}
	provider, ok := client.(interface{ DNS01ChallengeRecord(string) (string, error) })
	if !ok {
		return errors.New("DNS challenge provider unavailable")
	}
	for _, c := range auth.Challenges {
		if c == nil || c.Type != "dns-01" {
			continue
		}
		proof, e := provider.DNS01ChallengeRecord(c.Token)
		decoded, decodeErr := base64.RawURLEncoding.Strict().DecodeString(proof)
		if e != nil || decodeErr != nil || len(decoded) != 32 || len(proof) != 43 {
			return errors.New("invalid DNS challenge proof")
		}
		owner := "_acme-challenge." + req.Domain + "."
		defer func() {
			cleanup, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			if update(cleanup, req.DNSKey, owner, proof, false) != nil {
				err = errors.Join(err, errors.New("DNS challenge cleanup failed"))
			}
		}()
		if err = update(ctx, req.DNSKey, owner, proof, true); err != nil {
			return err
		}
		if err = wait(ctx, owner, proof); err != nil {
			return err
		}
		if _, err = client.Accept(ctx, c); err != nil {
			return fmt.Errorf("accept DNS challenge: %w", err)
		}
		final, e := client.WaitAuthorization(ctx, url)
		if e != nil || final == nil || final.Status != acme.StatusValid {
			return errors.New("DNS challenge validation failed")
		}
		return nil
	}
	return errors.New("no DNS challenge offered")
}

func updateChallenge(ctx context.Context, key, owner, proof string, add bool) error {
	action := "delete " + owner + " TXT"
	if add {
		action = "add " + owner + " 60 TXT"
	}
	limited, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(limited, "/usr/bin/nsupdate", "-v", "-k", key)
	cmd.Stdin = strings.NewReader(fmt.Sprintf("server 127.0.0.1\nzone %s\nupdate %s \"%s\"\nsend\n", owner, action, proof))
	if cmd.Run() != nil {
		return errors.New("local DNS challenge update failed, check the dedicated zone and TSIG policy")
	}
	return nil
}

func waitChallenge(ctx context.Context, owner, proof string) error {
	probe, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	for {
		visible := true
		for _, server := range []string{"1.1.1.1:53", "8.8.8.8:53"} {
			resolver := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, server)
			}}
			records, err := resolver.LookupTXT(probe, owner)
			if err != nil || !slices.Contains(records, proof) {
				visible = false
				break
			}
		}
		if visible {
			return nil
		}
		select {
		case <-probe.Done():
			return fmt.Errorf("%w: public DNS challenge has not propagated", types.ErrACMEChallengePending)
		case <-time.After(3 * time.Second):
		}
	}
}
