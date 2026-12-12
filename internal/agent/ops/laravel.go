package ops

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/nakroteck/nakpanel/internal/types"
)

// Only the tenant CLI reads the environment, via systemd. Artisan output can
// include credentials and SQL so it must never be returned in a panel error.
func (p *PHPApplicationProvisioner) migrateLaravel(ctx context.Context, spec types.PHPApplicationSpec, paths phpApplicationPaths, envFile string) error {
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
	args = append(args, "migrate", "--force", "--no-interaction")
	if _, err = p.runner.Run(ctx, "systemd-run", args...); err != nil {
		return errors.New("Laravel migration failed or timed out. Check the database and backup before retrying")
	}
	return nil
}
