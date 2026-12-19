package nativeapp

import "fmt"

// Release and State are shared by publication and authenticated server recovery.
// Recovery always rewrites Running before installing a restored selection.
type Release struct {
	ID            int64
	Runtime       Runtime
	PackageSHA256 string `json:",omitempty"`
}

type State struct {
	SiteID, Revision  int64
	Domain            string
	Owner             Identity
	Current, Previous Release
	Running           bool
	RecoveryPending   bool
}

func (s State) UnitName() string {
	return fmt.Sprintf("nakpanel-native-%d-%d-%d", s.Owner.SubscriptionID, s.SiteID, s.Current.ID)
}

const Root = "/var/lib/nakpanel-native"
const EnableMarker = "/etc/nakpanel/native-apps.enabled"

// HeldRoute retains the archived unit identity without connecting to it.
func HeldRoute(unit string) string { return "return 503; # restore " + unit }
