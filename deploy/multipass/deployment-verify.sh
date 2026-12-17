#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
source "${SCRIPT_DIR}/common.sh"
init_qualification_run
VM_NAME="${NAKPANEL_MULTIPASS_VM}"
IMAGE="${NAKPANEL_MULTIPASS_IMAGE}"
ROOT_DIR="$(cd "${SCRIPT_DIR}/../.." && pwd -P)"

echo "Preparing owned Nakpanel deployment VM: ${VM_NAME} (${IMAGE})"
# A clean qualification requires a fresh run; never delete an existing guest.
if multipass info "${VM_NAME}" >/dev/null 2>&1; then
  echo "qualification requires a fresh VM name/run token" >&2
  exit 1
fi
# Current native PHP/cache and disaster-recovery gates need build/backup headroom.
ensure_vm 4 6G 48G

export NAKPANEL_MULTIPASS_VM="${VM_NAME}"
export NAKPANEL_MULTIPASS_IMAGE="${IMAGE}"
# Install the current full stack before its operational acceptance gates.
# Historical phase scripts remain available for debugging legacy contracts.
"${ROOT_DIR}/deploy/multipass/current-install-verify.sh"
NAKPANEL_SKIP_PRIOR_PHASES=1 "${ROOT_DIR}/deploy/multipass/native-hosting-verify.sh"
NAKPANEL_SKIP_PRIOR_PHASES=1 "${ROOT_DIR}/deploy/multipass/valkey-platform-verify.sh"
# Run the adversarial boundary suite against the same fully provisioned VM.
NAKPANEL_SKIP_PRIOR_PHASES=1 "${ROOT_DIR}/deploy/multipass/security-verify.sh"
# Phase 29 runs last: its upgrade, reboot, and disaster-recovery legs mutate
# the VM the earlier suites already validated.
NAKPANEL_SKIP_PRIOR_PHASES=1 "${ROOT_DIR}/deploy/multipass/phase29-verify.sh"
# Phase 30 is the final gate. It installs the current worktree over the
# synthetic Phase 29 upgrade version, then proves Classic WordPress and native
# managed PHP on the same server without rebuilding the VM.
NAKPANEL_SKIP_PRIOR_PHASES=1 "${ROOT_DIR}/deploy/multipass/phase30-verify.sh"
# Phase 31 is the final gate. It validates production service-plan lifecycle,
# runtime readiness, immutable revisions, impact previews, synchronization,
# and non-destructive subscription compliance on the same live server.
NAKPANEL_SKIP_PRIOR_PHASES=1 "${ROOT_DIR}/deploy/multipass/phase31-verify.sh"
# Phase 32 is the final product gate. It provisions a plan-backed Classic site
# and exercises the routed WordPress Toolkit without manufacturing state.
NAKPANEL_SKIP_PRIOR_PHASES=1 "${ROOT_DIR}/deploy/multipass/phase32-verify.sh"
# Phase 33 is the final safety gate. It proves backup-gated uninstall,
# database provenance, non-destructive domain preservation, and reinstall.
NAKPANEL_SKIP_PRIOR_PHASES=1 "${ROOT_DIR}/deploy/multipass/phase33-verify.sh"
# Phase 34 verifies protected domain GoAccess reports and privacy boundaries.
NAKPANEL_SKIP_PRIOR_PHASES=1 "${ROOT_DIR}/deploy/multipass/phase34-verify.sh"
# Final product gate: scoped domain removal, retry and retained-data recovery.
NAKPANEL_SKIP_PRIOR_PHASES=1 "${ROOT_DIR}/deploy/multipass/domain-removal-verify.sh"

VM_IP="$(vm_ip)"
if [[ -z "${VM_IP}" ]]; then
  echo "could not determine ${VM_NAME} IPv4 address" >&2
  exit 1
fi

echo "Single-VM deployment verification passed for ${VM_NAME} (${VM_IP})."
