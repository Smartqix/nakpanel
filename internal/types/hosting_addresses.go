package types

type HostingAddresses struct {
	Available     []string
	Pool          []HostingAddress
	Subscriptions []HostingSubscriber
	Zones         []HostingZone
	SelectedSite  int64
}
type HostingAddress struct {
	IP              string
	SubscriptionID  int64
	Default, Online bool
	Uses            int
}
type HostingSubscriber struct {
	ID           int64
	Plan, Domain string
}
type HostingZone struct {
	SiteID, SubscriptionID, Revision      int64
	Domain, IPv4, IPv6, ServiceIP, Status string
	Dedicated                             bool
}
type HostingAddressChange struct {
	Action, IP, IPv6                 string
	SubscriptionID, SiteID, Revision int64
}
