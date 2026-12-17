package types

const OpControlHostPower = "control_host_power"

const (
	HostPowerReboot   = "reboot"
	HostPowerShutdown = "shutdown"
)

// HostPowerReq deliberately carries only a registry action. The agent maps the
// action to a fixed systemd invocation and never accepts commands or arguments.
type HostPowerReq struct {
	Action      string `json:"action"`
	OperationID string `json:"operation_id"`
	ActorUserID int64  `json:"-"`
}

type HostPowerResult struct {
	Action   string `json:"action"`
	Accepted bool   `json:"accepted"`
}
