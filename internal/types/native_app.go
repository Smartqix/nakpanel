package types

import (
	"errors"
	"strings"
	"unicode/utf8"
)

const OpNativeApp = "native_app"
const MaxNativeSource = 64 << 10
const MaxNativeArchive = 512 << 10

type NativeCommand struct {
	Action   string
	Revision int64
	Runtime  string
	Source   string
	Archive  []byte `json:",omitempty"`
}

func (c NativeCommand) Validate() error {
	if c.Revision >= 0 {
		switch c.Action {
		case "status", "start", "stop", "rollback", "remove":
			if c.Runtime == "" && c.Source == "" && len(c.Archive) == 0 {
				return nil
			}
		case "deploy":
			if len(c.Archive) > 0 {
				if c.Source == "" && len(c.Archive) <= MaxNativeArchive && (c.Runtime == "node" || c.Runtime == "python") {
					return nil
				}
				break
			}
			if (c.Runtime == "node" || c.Runtime == "python") && len(c.Source) <= MaxNativeSource && strings.TrimSpace(c.Source) != "" && utf8.ValidString(c.Source) && !strings.ContainsRune(c.Source, 0) {
				return nil
			}
		}
	}
	return errors.New("invalid native application action, revision or source")
}

type NativeRequest struct {
	Recovery bool
	Command  NativeCommand
	Account  EnsureSubscriptionAccountReq
}

type NativeStatus struct {
	PreviousRuntime                               string
	Enabled, Running, Healthy, Reserved, Packaged bool
	Revision, ReleaseID, PreviousID               int64
	Runtime                                       string
}
