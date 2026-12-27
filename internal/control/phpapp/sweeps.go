package phpapp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/nakroteck/nakpanel/internal/types"
	"github.com/riverqueue/river"
)

type SweepPHPApplicationsWorker struct {
	river.WorkerDefaults[SweepPHPApplicationsArgs]
	store *SQLStore
}

const sweepApplicationCandidatesSQL = `SELECT application.id,application.desired_revision
FROM php_applications application
JOIN sites site ON site.id=application.site_id AND site.web_mode=''
JOIN subscriptions subscription ON subscription.id=application.subscription_id
JOIN customers customer ON customer.id=subscription.customer_id
WHERE NOT nakpanel_subscription_ending(application.subscription_id)
AND (application.convergence_status<>'in_sync' OR application.applied_revision<application.desired_revision
 OR (application.hosting_mode='managed' AND (application.last_reconciled_at IS NULL
     OR application.last_reconciled_at<=now()-interval '5 minutes'))
 OR (application.observed_state='suspended' AND application.desired_state='active' AND site.desired_status='active'
     AND subscription.status='active' AND customer.status='active'
     AND (customer.reseller_id IS NULL OR EXISTS (
         SELECT 1 FROM reseller_accounts reseller JOIN reseller_subscriptions allocation ON allocation.reseller_id=reseller.id
         WHERE reseller.id=customer.reseller_id AND reseller.status='active' AND allocation.status='active')))
 OR (application.observed_state<>'suspended' AND (application.desired_state='suspended' OR site.desired_status<>'active'
     OR subscription.status<>'active' OR customer.status<>'active' OR (customer.reseller_id IS NOT NULL AND NOT EXISTS (
         SELECT 1 FROM reseller_accounts reseller JOIN reseller_subscriptions allocation ON allocation.reseller_id=reseller.id
         WHERE reseller.id=customer.reseller_id AND reseller.status='active' AND allocation.status='active'))))
)
AND NOT EXISTS (SELECT 1 FROM river_job job WHERE job.kind='reconcile_php_application'
    AND job.state IN ('available','pending','retryable','running','scheduled')
    AND job.args->>'application_id'=application.id::text
    AND job.args->>'desired_revision'=application.desired_revision::text)
ORDER BY COALESCE(application.last_reconciled_at,'epoch'::timestamptz),application.updated_at,application.id
LIMIT 100 FOR UPDATE OF application SKIP LOCKED`

const sweepWorkerCandidatesSQL = `SELECT application.id,application.desired_revision
FROM php_applications application
WHERE NOT nakpanel_subscription_ending(application.subscription_id) AND EXISTS (SELECT 1 FROM php_workers worker WHERE worker.application_id=application.id
 AND (worker.convergence_status<>'in_sync' OR worker.applied_revision<worker.desired_revision))
ORDER BY application.id LIMIT 100 FOR UPDATE OF application SKIP LOCKED`

func NewSweepPHPApplicationsWorker(store *SQLStore) *SweepPHPApplicationsWorker {
	return &SweepPHPApplicationsWorker{store: store}
}

func (w *SweepPHPApplicationsWorker) Work(ctx context.Context, _ *river.Job[SweepPHPApplicationsArgs]) error {
	if w == nil || w.store == nil || w.store.db == nil || w.store.river == nil {
		return errors.New("PHP application sweep is unavailable")
	}
	tx, err := w.store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, sweepApplicationCandidatesSQL)
	if err != nil {
		return err
	}
	type candidate struct{ id, revision int64 }
	var candidates []candidate
	for rows.Next() {
		var item candidate
		if err := rows.Scan(&item.id, &item.revision); err != nil {
			rows.Close()
			return err
		}
		candidates = append(candidates, item)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, candidate := range candidates {
		if _, err = w.store.river.InsertTx(ctx, tx, ReconcilePHPApplicationArgs{ApplicationID: candidate.id, DesiredRevision: candidate.revision}, nil); err != nil {
			return err
		}
	}
	workerRows, err := tx.QueryContext(ctx, sweepWorkerCandidatesSQL)
	if err != nil {
		return err
	}
	defer workerRows.Close()
	for workerRows.Next() {
		var applicationID, revision int64
		if err := workerRows.Scan(&applicationID, &revision); err != nil {
			return err
		}
		if _, err = w.store.river.InsertTx(ctx, tx, ReconcilePHPWorkersArgs{ApplicationID: applicationID, DesiredRevision: revision}, nil); err != nil {
			return err
		}
	}
	if err := workerRows.Err(); err != nil {
		return err
	}
	return tx.Commit()
}

type SweepPHPRuntimesWorker struct {
	river.WorkerDefaults[SweepPHPRuntimesArgs]
	store        *SQLStore
	capabilities CapabilityReader
}

func NewSweepPHPRuntimesWorker(store *SQLStore, capabilities CapabilityReader) *SweepPHPRuntimesWorker {
	return &SweepPHPRuntimesWorker{store: store, capabilities: capabilities}
}

const runtimeSweepTargetsSQL = `SELECT DISTINCT application.subscription_id,subscription.customer_id,` + applicationPHPVersionSQL + ` AS runtime_version
FROM php_applications application JOIN sites site ON site.id=application.site_id AND site.web_mode=''
JOIN subscriptions subscription ON subscription.id=application.subscription_id
ORDER BY application.subscription_id,runtime_version`

func (w *SweepPHPRuntimesWorker) Work(ctx context.Context, _ *river.Job[SweepPHPRuntimesArgs]) error {
	if w == nil || w.store == nil || w.store.db == nil || w.capabilities == nil {
		return errors.New("PHP runtime sweep is unavailable")
	}
	inventory, err := w.capabilities.RuntimeCapabilities(ctx)
	if err != nil {
		return err
	}
	byVersion := make(map[string]types.PHPRuntimeCapability, len(inventory.PHPRuntimes))
	for _, runtime := range inventory.PHPRuntimes {
		byVersion[runtime.Version] = runtime
	}
	rows, err := w.store.db.QueryContext(ctx, runtimeSweepTargetsSQL)
	if err != nil {
		return err
	}
	type target struct {
		subscriptionID, customerID int64
		version                    string
	}
	var targets []target
	for rows.Next() {
		var item target
		if err := rows.Scan(&item.subscriptionID, &item.customerID, &item.version); err != nil {
			rows.Close()
			return err
		}
		targets = append(targets, item)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	tx, err := w.store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	activeKeys := make(map[string]struct{}, len(targets)*3)
	for _, target := range targets {
		activeKeys[fmt.Sprintf("php:runtime:%d:%s", target.subscriptionID, target.version)] = struct{}{}
		activeKeys[fmt.Sprintf("php:runtime-missing:%d:%s", target.subscriptionID, target.version)] = struct{}{}
		activeKeys[fmt.Sprintf("php:end-of-support:%d:%s", target.subscriptionID, target.version)] = struct{}{}
	}
	warningRows, err := tx.QueryContext(ctx, `SELECT dedupe_key FROM notifications
WHERE resolved_at IS NULL AND kind IN ('php_runtime_unsupported','php_runtime_missing','php_end_of_support')
ORDER BY dedupe_key FOR UPDATE`)
	if err != nil {
		return err
	}
	var staleKeys []string
	for warningRows.Next() {
		var key string
		if err := warningRows.Scan(&key); err != nil {
			warningRows.Close()
			return err
		}
		if _, active := activeKeys[key]; !active {
			staleKeys = append(staleKeys, key)
		}
	}
	if err := warningRows.Err(); err != nil {
		warningRows.Close()
		return err
	}
	if err := warningRows.Close(); err != nil {
		return err
	}
	for _, key := range staleKeys {
		if err := resolveNotificationTx(ctx, tx, key); err != nil {
			return err
		}
	}
	for _, target := range targets {
		runtime, exists := byVersion[target.version]
		legacyKey := fmt.Sprintf("php:runtime:%d:%s", target.subscriptionID, target.version)
		missingKey := fmt.Sprintf("php:runtime-missing:%d:%s", target.subscriptionID, target.version)
		supportKey := fmt.Sprintf("php:end-of-support:%d:%s", target.subscriptionID, target.version)
		if err := resolveNotificationTx(ctx, tx, legacyKey); err != nil {
			return err
		}
		if !exists || !runtime.Ready {
			body := fmt.Sprintf("PHP %s is not ready on this server.", target.version)
			if exists && len(runtime.ValidationErrors) > 0 {
				body += " " + strings.Join(runtime.ValidationErrors, "; ")
			}
			if err := upsertNotificationTx(ctx, tx, target.subscriptionID, target.customerID, "php_runtime_missing", "critical", "PHP runtime unavailable", safeMessage(body), missingKey); err != nil {
				return err
			}
			if err := resolveNotificationTx(ctx, tx, supportKey); err != nil {
				return err
			}
			continue
		}
		if err := resolveNotificationTx(ctx, tx, missingKey); err != nil {
			return err
		}
		if runtime.SupportStatus == types.PHPSupportUnsupported || runtime.SupportStatus == types.PHPSupportSecuritySupported {
			severity, title := "critical", "PHP runtime is end of support"
			if runtime.SupportStatus == types.PHPSupportSecuritySupported {
				severity, title = "warning", "PHP runtime is in security support"
			}
			if err := upsertNotificationTx(ctx, tx, target.subscriptionID, target.customerID, "php_end_of_support", severity, title,
				fmt.Sprintf("PHP %s support status is %s. Plan an upgrade.", target.version, runtime.SupportStatus), supportKey); err != nil {
				return err
			}
			continue
		}
		if err := resolveNotificationTx(ctx, tx, supportKey); err != nil {
			return err
		}
	}
	return tx.Commit()
}
