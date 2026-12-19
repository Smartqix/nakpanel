// Package nativeapp plans isolated, opt-in application releases. Plans contain only
// derived paths and fixed commands. This package does not install or start units.
package nativeapp

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/nakroteck/nakpanel/internal/site"
	"github.com/nakroteck/nakpanel/internal/types"
)

type Runtime string

const (
	Node   Runtime = "node"
	Python Runtime = "python"
)

var ErrDisabled = errors.New("native application hosting is disabled")

// Pilot must be explicitly enabled by a trusted caller. Neither the account
// snapshot nor its resolved Unix identity can be supplied by the application.
type Pilot struct{ Enabled bool }

// Identity is the verified host account bound to the subscription snapshot.
type Identity struct {
	SubscriptionID int64
	Username       string
	UID, GID       int
}

// Plan is deliberately immutable outside this package. Its zero value cannot
// be activated. Releases belong to a single site and subscription.
type Plan struct {
	owner                                    Identity
	siteID, releaseID                        int64
	domain, unit, socket, directory, command string
	cpu, memory, tasks                       int
}

func (p Plan) SocketPath() string       { return p.socket }
func (p Plan) UnitName() string         { return p.unit }
func (p Plan) ReleaseDirectory() string { return p.directory }
func (p Plan) ReleaseID() int64         { return p.releaseID }

// Plan uses a server-owned, immutable staging tree outside writable tenant
// home directories. The release must already be populated and validated.
func (pilot Pilot) Plan(account types.EnsureSubscriptionAccountReq, owner Identity, siteID, releaseID int64, runtime Runtime) (Plan, error) {
	if !pilot.Enabled {
		return Plan{}, ErrDisabled
	}
	if account.SubscriptionID <= 0 || account.SubscriptionID != owner.SubscriptionID || account.Username != owner.Username ||
		site.ValidateUsername(owner.Username) != nil || account.HomePath != "/home/"+owner.Username ||
		owner.UID < site.TenantSystemIDMin || owner.UID > site.TenantSystemIDMax ||
		owner.GID < site.TenantSystemIDMin || owner.GID > site.TenantSystemIDMax || account.State != "active" || !account.Policy.Permissions.Hosting {
		return Plan{}, errors.New("active managed subscription identity required")
	}
	if siteID <= 0 || releaseID <= 0 {
		return Plan{}, errors.New("positive site and release IDs required")
	}
	var target *types.SubscriptionDomain
	for i := range account.Domains {
		if account.Domains[i].SiteID == siteID {
			if target != nil {
				return Plan{}, errors.New("ambiguous subscription site")
			}
			target = &account.Domains[i]
		}
	}
	if target == nil || target.State != "active" || !target.Policy.Permissions.Hosting ||
		site.ValidateDomain(target.Domain) != nil || target.DocumentRoot != filepath.Join(account.HomePath, "domains", target.Domain, "public_html") ||
		(target.HostingMode != "" && target.HostingMode != types.PHPHostingModeClassic) || target.Delivery.Mode != "" || target.Delivery.Target != "" || target.ActiveDeploymentID != 0 {
		return Plan{}, errors.New("active website belonging to this subscription required")
	}
	if !account.Policy.Permissions.AllowsRuntime(string(runtime)) || !target.Policy.Permissions.AllowsRuntime(string(runtime)) {
		return Plan{}, errors.New("runtime is not allowed by the hosting plan")
	}
	command := ""
	switch runtime {
	case Node:
		command = "/usr/bin/node ./app.mjs"
	case Python:
		command = "/usr/bin/python3 -I -B ./app.py"
	default:
		return Plan{}, errors.New("unsupported native runtime")
	}
	base, domain := account.Policy.Resources, target.Policy.Resources
	cpu := capLimit(100, base.CPUPercent, domain.CPUPercent)
	memory := capLimit(512, base.MemoryMB, domain.MemoryMB)
	tasks := capLimit(64, base.MaxTasks, domain.MaxTasks)
	if cpu < 1 || memory < 64 || tasks < 8 {
		return Plan{}, errors.New("insufficient subscription or website resources")
	}
	unit := fmt.Sprintf("nakpanel-native-%d-%d-%d", owner.SubscriptionID, siteID, releaseID)
	return Plan{
		owner: owner, siteID: siteID, releaseID: releaseID, domain: target.Domain, unit: unit,
		socket:    "/run/nakpanel-native/" + unit + ".sock",
		directory: fmt.Sprintf("/var/lib/nakpanel-native/releases/%d/%d/%d", owner.SubscriptionID, siteID, releaseID),
		command:   command, cpu: cpu, memory: memory, tasks: tasks,
	}, nil
}

// Hosting policies use -1 for unlimited, zero for disabled.
func capLimit(limit int, values ...int) int {
	for _, v := range values {
		if v != -1 {
			limit = min(limit, v)
		}
	}
	return limit
}

// Units returns a matching socket and service for offline inspection. Only
// systemd opens the listening socket. Applications inherit it as descriptor 3.
func (p Plan) Units() (socket, service string, err error) {
	if p.unit == "" {
		return "", "", ErrDisabled
	}
	socket = fmt.Sprintf(`[Unit]
Description=Nakpanel private application socket %s
ConditionPathExists=/etc/nakpanel/native-apps.enabled

[Socket]
ListenStream=%s
SocketUser=root
SocketGroup=www-data
SocketMode=0660
DirectoryMode=0755
Accept=no
RemoveOnStop=yes

[Install]
WantedBy=sockets.target
`, p.unit, p.socket)
	service = fmt.Sprintf(`[Unit]
Description=Nakpanel native application %[1]s
Requires=%[1]s.socket
After=%[1]s.socket
StartLimitIntervalSec=60
StartLimitBurst=3

[Service]
Type=exec
User=%[2]d
Group=%[3]d
Slice=user-%[2]d.slice
WorkingDirectory=%[4]s
ExecStart=%[5]s
Environment=NAKPANEL_RELEASE_ID=%[6]d
CPUQuota=%[7]d%%
MemoryMax=%[8]dM
MemorySwapMax=0
TasksMax=%[9]d
LimitNOFILE=512
LimitCORE=0
UMask=0077
PrivateTmp=yes
PrivateIPC=yes
PrivateDevices=yes
PrivateNetwork=yes
RestrictAddressFamilies=AF_UNIX
ProtectSystem=strict
ProtectHome=yes
TemporaryFileSystem=/var/lib/nakpanel-native:ro
BindReadOnlyPaths=%[4]s
ProtectProc=invisible
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictNamespaces=yes
RestrictSUIDSGID=yes
LockPersonality=yes
NoNewPrivileges=yes
CapabilityBoundingSet=
AmbientCapabilities=
InaccessiblePaths=-/run -/etc/nakpanel -/var/lib/nakpanel
Restart=on-failure
RestartSec=2
LogRateLimitIntervalSec=30s
LogRateLimitBurst=100
TimeoutStopSec=3
KillMode=control-group
`, p.unit, p.owner.UID, p.owner.GID, p.directory, p.command, p.releaseID, p.cpu, p.memory, p.tasks)
	return socket, service, nil
}
