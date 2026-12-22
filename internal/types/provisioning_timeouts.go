package types

import "time"

// Bound the privileged operation even if the caller disconnects. Queue workers
// allow additional time for policy checks, status writes and follow-up work.
const (
	SiteProvisionTimeout      = 5 * time.Minute
	DatabaseProvisionTimeout  = 3 * time.Minute
	WordPressOperationTimeout = 10 * time.Minute
	ProvisioningOverhead      = time.Minute
)
