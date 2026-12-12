package quota

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	controlpolicy "github.com/nakroteck/nakpanel/internal/control/policy"
	"github.com/nakroteck/nakpanel/internal/site"
	"github.com/nakroteck/nakpanel/internal/types"
)

func (s *SQLStore) MailSitePolicy(ctx context.Context, domain string) (int64, int64, types.HostingPolicy, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return 0, 0, types.HostingPolicy{}, err
	}
	defer tx.Rollback()
	var siteID, subscriptionID int64
	err = tx.QueryRowContext(ctx, `SELECT id,subscription_id FROM sites WHERE domain=$1 AND status='active'`, site.NormalizeDomain(domain)).Scan(&siteID, &subscriptionID)
	if err != nil {
		return 0, 0, types.HostingPolicy{}, err
	}
	policy, err := EffectiveSitePolicyTx(ctx, tx, siteID)
	return siteID, subscriptionID, policy, err
}

func (s *SQLStore) SiteDomain(ctx context.Context, siteID int64) (string, error) {
	var domain string
	err := s.db.QueryRowContext(ctx, `SELECT domain FROM sites WHERE id=$1`, siteID).Scan(&domain)
	return domain, err
}

func (s *SQLStore) SiteRuntimeIdentity(ctx context.Context, siteID int64) (string, string, error) {
	var username, domain string
	err := s.db.QueryRowContext(ctx, `SELECT username,domain FROM sites WHERE id=$1`, siteID).Scan(&username, &domain)
	return username, domain, err
}

func (s *SQLStore) SetTLSAutoRenew(ctx context.Context, siteID int64, enabled bool) error {
	result, err := s.db.ExecContext(ctx, `UPDATE sites SET tls_auto_renew=$2,updated_at=now() WHERE id=$1`, siteID, enabled)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *SQLStore) UpdateSiteSettings(ctx context.Context, req types.UpdateSiteSettingsReq) error {
	if s == nil || s.db == nil || s.river == nil {
		return errors.New("hosting settings reconciliation queue is unavailable")
	}
	if req.SiteID <= 0 {
		return errors.New("site id is required")
	}
	req.DesiredStatus = strings.ToLower(strings.TrimSpace(req.DesiredStatus))
	if !req.PreserveStatus && req.DesiredStatus != "active" && req.DesiredStatus != "suspended" {
		return errors.New("site status must be active or suspended")
	}
	req.DesiredPHPVersion = strings.TrimSpace(req.DesiredPHPVersion)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var username, domain, currentPHP, desiredPHP, desiredStatus, tlsStatus string
	var desiredHTTPS bool
	var mode types.PHPHostingMode
	var appPHP string
	err = tx.QueryRowContext(ctx, `SELECT site.username,site.domain,site.php_version,site.desired_php_version,site.tls_status,
site.desired_status,site.desired_https_redirect,app.hosting_mode,app.php_version
FROM sites site JOIN php_applications app ON app.site_id=site.id
WHERE site.id=$1 AND site.removal_state='none' FOR UPDATE OF site,app`, req.SiteID).Scan(&username, &domain, &currentPHP, &desiredPHP, &tlsStatus, &desiredStatus, &desiredHTTPS, &mode, &appPHP)
	if err != nil {
		return err
	}
	if req.PreserveStatus {
		req.DesiredStatus = desiredStatus
	}
	if req.PreserveHTTPSRedirect {
		req.DesiredHTTPSRedirect = desiredHTTPS
	}
	effective, err := EffectiveSitePolicyTx(ctx, tx, req.SiteID)
	if err != nil {
		return err
	}
	if effective.Delivery.Mode != "" && req.DesiredPHPVersion != "" && req.DesiredPHPVersion != desiredPHP {
		return errors.New("this domain does not use PHP")
	}
	limits := SiteResourceLimitsFromPolicy(effective)
	if req.DesiredPHPVersion == "" {
		req.DesiredPHPVersion = desiredPHP
	} else {
		if mode == types.PHPHostingModeManaged && req.DesiredPHPVersion != appPHP {
			return errors.New("change the managed runtime version in PHP Application settings")
		}
		if !slices.Contains(effective.PHP.AllowedVersions, req.DesiredPHPVersion) {
			return fmt.Errorf("PHP %s is not allowed by this subscription", req.DesiredPHPVersion)
		}
	}
	if !req.PreserveHTTPSRedirect && req.DesiredHTTPSRedirect && tlsStatus != "active" {
		return errors.New("https redirect requires an active certificate")
	}
	if _, err = tx.ExecContext(ctx, `UPDATE sites SET desired_status=$2,desired_php_version=$3,desired_https_redirect=$4,settings_status='pending',settings_error='',updated_at=now() WHERE id=$1`, req.SiteID, req.DesiredStatus, req.DesiredPHPVersion, req.DesiredHTTPSRedirect); err != nil {
		return err
	}
	state := req.DesiredStatus
	_, err = s.river.InsertTx(ctx, tx, SetHostingStateArgs{SiteID: req.SiteID, SettingsKey: siteSettingsKey(state, req.DesiredPHPVersion, req.DesiredHTTPSRedirect, limits), Username: username, Domain: domain, PHPVersion: currentPHP, State: state}, nil)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// SSL setup changes only HTTPS intent; concurrent PHP/lifecycle intent remains authoritative.
func (s *SQLStore) EnableSiteHTTPS(ctx context.Context, siteID int64) error {
	if s == nil || s.db == nil || s.river == nil {
		return errors.New("HTTPS reconciliation queue is unavailable")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var subscriptionID int64
	if err = tx.QueryRowContext(ctx, `SELECT subscription_id FROM sites WHERE id=$1`, siteID).Scan(&subscriptionID); err != nil {
		return err
	}
	if err = LockSubscriptionMutationTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	if err = lockActiveSubscriptionTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	var username, domain, currentPHP, desiredPHP, status, tls, settings string
	var desiredRedirect, appliedRedirect bool
	if err = tx.QueryRowContext(ctx, `SELECT username,domain,php_version,desired_php_version,desired_status,tls_status,settings_status,desired_https_redirect,https_redirect
FROM sites WHERE id=$1 AND subscription_id=$2 FOR UPDATE`, siteID, subscriptionID).Scan(&username, &domain, &currentPHP, &desiredPHP, &status, &tls, &settings, &desiredRedirect, &appliedRedirect); err != nil {
		return err
	}
	if status != "active" {
		return errors.New("website is suspended; HTTPS setup cannot reactivate it")
	}
	if tls != "active" {
		return errors.New("HTTPS redirect requires an installed certificate")
	}
	if desiredRedirect && appliedRedirect && settings == "in_sync" {
		return tx.Commit()
	}
	policy, err := EffectiveSitePolicyTx(ctx, tx, siteID)
	if err != nil {
		return err
	}
	if !policy.Permissions.TLS {
		return errors.New("SSL is not enabled by the subscription")
	}
	if _, err = tx.ExecContext(ctx, `UPDATE sites SET desired_https_redirect=true,tls_auto_renew=true,settings_status='pending',settings_error='',updated_at=now() WHERE id=$1`, siteID); err != nil {
		return err
	}
	_, err = s.river.InsertTx(ctx, tx, SetHostingStateArgs{SiteID: siteID, SettingsKey: siteSettingsKey(status, desiredPHP, true, SiteResourceLimitsFromPolicy(policy)), Username: username, Domain: domain, PHPVersion: currentPHP, State: status}, nil)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLStore) UpdateSitePHPSettings(ctx context.Context, req types.UpdateSitePHPSettingsReq) error {
	if strings.TrimSpace(req.DesiredPHPVersion) == "" {
		return errors.New("a PHP version is required")
	}
	return s.changeSitePHPSettings(ctx, req, false)
}

func (s *SQLStore) changeSitePHPSettings(ctx context.Context, req types.UpdateSitePHPSettingsReq, resetTuning bool) error {
	if s == nil || s.db == nil || s.river == nil {
		return errors.New("PHP settings reconciliation queue is unavailable")
	}
	if req.SiteID <= 0 {
		return errors.New("site id is required")
	}
	req.DesiredPHPVersion = strings.TrimSpace(req.DesiredPHPVersion)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var subscriptionID int64
	if err = tx.QueryRowContext(ctx, `SELECT subscription_id FROM sites WHERE id=$1`, req.SiteID).Scan(&subscriptionID); err != nil {
		return err
	}
	if err = lockActiveSubscriptionTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	var job SetHostingStateArgs
	var desiredRedirect bool
	var hostingMode types.PHPHostingMode
	var applicationPHP, desiredPHP string
	err = tx.QueryRowContext(ctx, `SELECT site.id,site.username,site.domain,site.php_version,site.desired_status,
site.desired_https_redirect,site.desired_php_version,app.hosting_mode,app.php_version
FROM sites site JOIN php_applications app ON app.site_id=site.id AND app.subscription_id=site.subscription_id
WHERE site.id=$1 AND site.subscription_id=$2 AND site.removal_state='none' AND site.web_mode='' FOR UPDATE OF site,app`,
		req.SiteID, subscriptionID).Scan(&job.SiteID, &job.Username, &job.Domain, &job.PHPVersion, &job.State,
		&desiredRedirect, &desiredPHP, &hostingMode, &applicationPHP)
	if err != nil {
		return err
	}
	if req.DesiredPHPVersion == "" {
		req.DesiredPHPVersion = desiredPHP
		if hostingMode == types.PHPHostingModeManaged {
			req.DesiredPHPVersion = applicationPHP
		}
	} else if hostingMode == types.PHPHostingModeManaged && req.DesiredPHPVersion != applicationPHP {
		return errors.New("change the managed runtime version in PHP Application settings")
	}
	base, subscriptionPatch, err := effectiveSubscriptionPolicyTx(ctx, tx, subscriptionID)
	if err != nil {
		return err
	}
	inherited, err := controlpolicy.Resolve(base, subscriptionPatch, nil)
	if err != nil {
		return err
	}
	currentPatch, err := sitePolicyPatchTx(ctx, tx, req.SiteID)
	if err != nil {
		return err
	}
	var mergedPatch json.RawMessage
	if resetTuning {
		mergedPatch, err = removeSitePolicyScope(currentPatch, "php")
	} else {
		mergedPatch, err = mergeSitePHPTuning(currentPatch, req.PolicyPatch, hostingMode)
	}
	if err != nil {
		return err
	}
	effective, err := controlpolicy.Resolve(base, subscriptionPatch, mergedPatch)
	if err != nil {
		return err
	}
	if err = controlpolicy.ValidateSiteWithin(effective, inherited); err != nil {
		return fmt.Errorf("site policy exceeds subscription: %w", err)
	}
	allowed := false
	for _, version := range effective.PHP.AllowedVersions {
		if version == req.DesiredPHPVersion {
			allowed = true
			break
		}
	}
	if !allowed {
		return fmt.Errorf("PHP %s is not allowed by this subscription", req.DesiredPHPVersion)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO site_policy_overrides(site_id,policy_patch,updated_by)
VALUES($1,$2,$3) ON CONFLICT(site_id) DO UPDATE SET policy_patch=EXCLUDED.policy_patch,updated_by=EXCLUDED.updated_by,updated_at=now()`, req.SiteID, []byte(mergedPatch), nullableInt64(req.ActorUserID)); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE sites SET desired_php_version=$2,settings_status='pending',settings_error='',updated_at=now() WHERE id=$1`, req.SiteID, req.DesiredPHPVersion); err != nil {
		return err
	}
	job.SettingsKey = siteSettingsKey(job.State, req.DesiredPHPVersion, desiredRedirect, SiteResourceLimitsFromPolicy(effective))
	if _, err = s.river.InsertTx(ctx, tx, job, nil); err != nil {
		return fmt.Errorf("enqueue PHP settings: %w", err)
	}
	return tx.Commit()
}

// PHP forms may submit just a version or a subset of the existing pool settings.
func mergeSitePHPTuning(existing, incoming json.RawMessage, mode types.PHPHostingMode) (json.RawMessage, error) {
	if len(incoming) == 0 {
		return existing, nil
	}
	var changes map[string]json.RawMessage
	if err := json.Unmarshal(incoming, &changes); err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return existing, nil
	}
	php, ok := changes["php"]
	if !ok || len(changes) != 1 || string(php) == "null" {
		return nil, errors.New("PHP settings can only update PHP tuning")
	}
	if mode == types.PHPHostingModeManaged {
		var settings map[string]json.RawMessage
		if err := json.Unmarshal(php, &settings); err != nil {
			return nil, err
		}
		for key := range settings {
			switch key {
			case "fpm_max_children", "fpm_max_requests", "memory_limit_mb":
			default:
				return nil, fmt.Errorf("managed PHP tuning does not support %s", key)
			}
		}
	}
	var scopes map[string]json.RawMessage
	if err := json.Unmarshal(existing, &scopes); err != nil {
		return nil, err
	}
	// Site policy overrides are objects. Preserve other scopes and unsubmitted PHP keys.
	if scopes == nil {
		scopes = make(map[string]json.RawMessage)
	}
	updated, err := mergeSitePolicyPatch(scopes["php"], php)
	if err != nil {
		return nil, err
	}
	scopes["php"] = updated
	return json.Marshal(scopes)
}

func (s *SQLStore) ChangeSubscriptionPlans(ctx context.Context, ids []int64, planID int64) error {
	if len(ids) == 0 || planID <= 0 {
		return errors.New("subscriptions and plan are required")
	}
	if s == nil || s.db == nil {
		return errors.New("quota database is not configured")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	plan, err := selectPlanForUpdateTx(ctx, tx, planID)
	if err != nil {
		return err
	}
	if !plan.IsActive {
		return fmt.Errorf("plan %q is inactive", plan.Name)
	}
	for _, id := range uniqueSortedIDs(ids) {
		if err = LockSubscriptionMutationTx(ctx, tx, id); err != nil {
			return err
		}
		var resellerID, previousPlanID int64
		var status, previousMode string
		if err = tx.QueryRowContext(ctx, `SELECT COALESCE(c.reseller_id,0),s.status,COALESCE(s.plan_id,0),s.sync_mode FROM subscriptions s JOIN customers c ON c.id=s.customer_id WHERE s.id=$1 FOR UPDATE OF s,c`, id).Scan(&resellerID, &status, &previousPlanID, &previousMode); err != nil {
			return err
		}
		if resellerID != plan.ResellerID {
			return errors.New("plan and subscription must belong to the same provider")
		}
		if _, err = subscriptionOversellWarningForSubscriptionTx(ctx, tx, id, plan, status); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE subscriptions SET plan_id=$2,sync_mode='synced',sync_status='pending',sync_error='',updated_at=now() WHERE id=$1`, id, planID); err != nil {
			return err
		}
		cause := resolvePlanHistory
		if previousPlanID != planID || previousMode != "synced" {
			cause = requireFullSync
		}
		if err = syncSubscriptionWithCauseTx(ctx, tx, id, true, cause); err != nil {
			return err
		}
		if err = s.markSubscriptionPendingTx(ctx, tx, id); err != nil {
			return err
		}
		if err = s.enqueueSubscriptionHostingStateTx(ctx, tx, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *SQLStore) ChangeSubscriptionSubscriber(ctx context.Context, ids []int64, customerID int64) error {
	if len(ids) == 0 || customerID <= 0 {
		return errors.New("subscriptions and customer are required")
	}
	if s == nil || s.db == nil {
		return errors.New("quota database is not configured")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	target, err := selectCustomerTx(ctx, tx, customerID)
	if err != nil {
		return err
	}
	if target.Status != "active" {
		return fmt.Errorf("customer %d is %s", target.ID, target.Status)
	}
	for _, id := range uniqueSortedIDs(ids) {
		if err = LockSubscriptionMutationTx(ctx, tx, id); err != nil {
			return err
		}
		var resellerID int64
		if err = tx.QueryRowContext(ctx, `SELECT COALESCE(c.reseller_id,0) FROM subscriptions s JOIN customers c ON c.id=s.customer_id WHERE s.id=$1 FOR UPDATE OF s,c`, id).Scan(&resellerID); err != nil {
			return err
		}
		if resellerID != target.ResellerID {
			return errors.New("subscriber and subscription must belong to the same provider")
		}
		if _, err = tx.ExecContext(ctx, `UPDATE subscriptions SET customer_id=$2,customer_user_id=$3,updated_at=now() WHERE id=$1`, id, customerID, nullableInt64(target.LoginUserID)); err != nil {
			return err
		}
		if err = relinkSubscriptionResourcesToCustomerTx(ctx, tx, id, customerID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func uniqueSortedIDs(ids []int64) []int64 {
	seen := make(map[int64]struct{}, len(ids))
	result := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}
