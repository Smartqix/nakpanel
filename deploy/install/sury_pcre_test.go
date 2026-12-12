package install

import (
	"os"
	"os/exec"
	"testing"
)

func TestFreshSuryPCREException(t *testing.T) {
	for _, tc := range []struct {
		mode        string
		ok, install bool
	}{
		{"needed", true, true}, {"ubuntu sufficient", true, false}, {"upgrade", false, false}, {"existing", false, false}, {"native", false, false}, {"foreign", false, false}, {"other package", false, false}, {"wrong suite", false, false}, {"unrelated change", false, false}, {"remove", false, false}, {"still broken", false, false},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			cmd := exec.Command("bash", "-c", `set -euo pipefail
source ./platform.sh
MODE=fresh;have_binaries=0;NAKPANEL_PLATFORM_ID=ubuntu-26.04-sury
case "$TEST" in upgrade) MODE=upgrade;;existing) have_binaries=1;;native) NAKPANEL_PLATFORM_ID=ubuntu-26.04-native;;esac
apt-cache(){
  [[ "$*" == *'policy libpcre2-8-0' ]] || return 7
  pref="${2#Dir::Etc::preferences=}"
  grep -qx 'Package: libpcre2-8-0' "$pref"
  grep -qx 'Pin: release o=deb.sury.org,n=resolute' "$pref"
  origin=https://packages.sury.org/php; suite=resolute;package=libpcre2-8-0
  case "$TEST" in foreign) origin=https://other.test/php;; 'wrong suite') suite=noble;;'other package') package=libpcre2-16-0;;esac
  printf '%s:\n  Candidate: 10.49-1+debsuryorg26.04.1+1\n  Version table:\n     10.49-1+debsuryorg26.04.1+1 500\n        -1 %s %s/main arm64 Packages\n' "$package" "$origin" "$suite"
}
apt-get(){
  if [[ "$*" == *php8.3-fpm* ]];then
    [[ "$TEST" == 'ubuntu sufficient' || "$*" == *Dir::Etc::preferences=* && "$TEST" != 'still broken' || -e "$LOG" ]]
    return
  fi
  [[ "$*" == *'libpcre2-8-0=10.49-1+debsuryorg26.04.1+1'* && "$*" == *'--no-remove'* ]] || return 9
  if [[ "$*" == *--simulate* ]];then
    echo 'Inst libpcre2-8-0 [10.46] (10.49-1+debsuryorg26.04.1+1 resolute [arm64])'
    case "$TEST" in 'unrelated change') echo 'Inst libc6 (99)' ;; remove) echo 'Remv nginx' ;;esac
    return 0
  fi
  touch "$LOG"
}
nakpanel_resolve_packages php8.3-fpm php8.4-fpm php8.5-fpm
`)
			log := t.TempDir() + "/install"
			cmd.Env = append(os.Environ(), "TEST="+tc.mode, "LOG="+log)
			out, err := cmd.CombinedOutput()
			if (err == nil) != tc.ok {
				t.Fatalf("resolution: %v %s", err, out)
			}
			if _, err = os.Stat(log); (err == nil) != tc.install {
				t.Fatalf("unexpected install: %v %s", err, out)
			}
		})
	}
}
