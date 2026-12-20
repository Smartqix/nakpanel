package wordpress

import "github.com/nakroteck/nakpanel/internal/types"

// Validate both when queuing the recovery backup and immediately before
// sending the command. Changing the plan or refreshing inventory can revoke it.
func validateSubsiteOperation(policy types.HostingPolicy, i Instance, action types.WordPressAction, target types.WordPressTargetType, slug string) error {
	if !policy.Permissions.Hosting || !policy.Permissions.WordPressToolkit || !policy.Permissions.WordPressMultisite ||
		!policy.Permissions.Backups || !policy.Backups.Enabled || policy.Resources.MaxBackups == 0 {
		return ErrDisabled
	}
	sub, ok := i.Inventory.Subsite(slug)
	if !action.SubsiteAction() || !action.ValidComponentTarget(target, slug, "") || !ok ||
		sub.Archived != (action == types.WordPressActionUnarchiveSubsite) || !i.DatabaseManaged || i.DatabaseID <= 0 ||
		i.MaintenanceMode || i.ChecksumStatus != "valid" || i.ObservedState != "healthy" || i.DesiredState != "present" || i.LastScannedAt.IsZero() {
		return ErrInvalidInput
	}
	return nil
}
