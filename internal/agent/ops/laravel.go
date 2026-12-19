package ops

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/nakroteck/nakpanel/internal/types"
)

// Only the tenant CLI reads the environment, via systemd. Artisan output can
// include credentials and SQL so it must never be returned in a panel error.
func (p *PHPApplicationProvisioner) runLaravelStep(ctx context.Context, spec types.PHPApplicationSpec, paths phpApplicationPaths, envFile, step string) error {
	var action []string
	var failure string
	switch step {
	case "migrate":
		action = []string{"migrate", "--force", "--no-interaction"}
		failure = "Laravel migration failed or timed out. Check the database and backup before retrying"
	case "route:cache":
		action = []string{"route:cache", "--no-interaction"}
		failure = "Laravel route cache failed or timed out. Check the candidate routes before deploying again"
	default:
		return errors.New("unknown Laravel deployment step")
	}
	runtime, err := resolvePHPRuntime(p.runtimeResolver, spec.PHPVersion)
	if err != nil {
		return err
	}
	binary, cli := runtime.CLICommand(filepath.Join(paths.candidateRelease, "artisan"))
	args := []string{"--quiet", "--wait", "--collect", "--pipe", "--uid=" + spec.Username, "--gid=" + spec.Username,
		"--slice=" + phpApplicationSliceName(spec.ApplicationID), "--working-directory=" + paths.candidateRelease,
		"--property=EnvironmentFile=" + envFile, "--property=NoNewPrivileges=yes", "--property=PrivateTmp=yes", "--property=ProtectSystem=strict",
		"--property=ProtectHome=read-only", "--property=ReadWritePaths=" + paths.sharedRoot, "--property=RuntimeMaxSec=300", "--property=TasksMax=64", binary}
	args = append(args, cli...)
	args = append(args, action...)
	if _, err = p.runner.Run(ctx, "systemd-run", args...); err != nil {
		return errors.New(failure)
	}
	return nil
}
