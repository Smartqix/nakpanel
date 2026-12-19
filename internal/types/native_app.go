package types

import (
	"errors"
	"strings"
	"unicode/utf8"
)

const OpNativeApp = "native_app"
const MaxNativeSource = 64 << 10

type NativeCommand struct {
	Action   string
	Revision int64
	Runtime  string
	Source   string
}

func (c NativeCommand) Validate() error {
	if c.Revision >= 0 {
		switch c.Action {
		case "status", "start", "stop", "rollback", "remove":
			if c.Runtime == "" && c.Source == "" {
				return nil
			}
		case "deploy":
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
	Enabled, Running, Healthy, Reserved bool
	Revision, ReleaseID, PreviousID     int64
	Runtime                             string
}
