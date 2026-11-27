# Progress

_Rewrite this file each session. Don't let it grow forever._

## Last known state

2026-11-28:
- **MR `!8`** (`feat/attackbox-env-session` -> `main`) is **MERGED** (`43ed641` on `origin/main` and `github/main`).
- **MR `!9`** (`feat/kali-slim-and-egress` -> `main`, `22a9ecc`, open) adds per-challenge `internet_allowed` egress opt-in (`nexus-internet=true` label + `nexus-challenge-internet` NetworkPolicy in `deploy/network-policy-prod.yaml`, **D-026**).
- `nexus-vm` (`:8081`) runs `43ed641` with `NEXUS_ENV_IMAGE=nexus-kali-slim:latest` (`cb39b8a84702`, 879.8 MiB loaded in `k8s.io` containerd), `NEXUS_MAX_SESSIONS=250`, and `NEXUS_ARTIFACT_ROOT=/var/lib/nexus/artifacts`. Live AttackBox Kali pod (`chal-sess-0f3ea7a0`) verified with `nmap`/`sqlmap`/`gobuster`/`python3`, `/artifacts/readme.txt`, and clean `DELETE`.

## Current task

- Goal: finish December P1/P2 backend/setup hardening before UI/theme rewrite, 3x load test, and final runbook.
- In scope (files/dirs): `deploy/setup.sh`, `.continuity/`.
- Out of scope: telemetry T1 MR (`feat/telemetry-t1-scrape-stack`), multi-tenancy/HA.
- Done when: `deploy/setup.sh` applies `resource-quota.yaml`, full 3-policy `network-policy-prod.yaml`, `/var/lib/nexus/artifacts`, and AttackBox env vars; `MR !9` is merged.

## Last session

- Verified `nexus-kali-slim:latest` (`cb39b8a84702`) live on `nexus-vm` as the AttackBox image (`NEXUS_ENV_IMAGE=nexus-kali-slim:latest`).
- Opened **MR `!9`** for `feat/kali-slim-and-egress` -> `main`.
- Verified `go build ./...`, `go vet ./...`, `go test ./...`, and `yaml.safe_load_all` (3 policies).

## Next up

1. Harden `deploy/setup.sh` (with `DECISIONS.md` entry since it is `stable`) to provision `/var/lib/nexus/artifacts`, `NEXUS_ENV_IMAGE`, `NEXUS_ARTIFACT_ROOT`, `NEXUS_MAX_SESSIONS`, `deploy/resource-quota.yaml`, and 3-policy `deploy/network-policy-prod.yaml`.
2. Timebox-check WireGuard -> pod SNAT on `nexus-vm` for per-user pod isolation; defer if NATed.
3. Merge **MR `!9`** (and setup hardening MR).
4. Run 3x peak load test once event host specs are known, write final event runbook, and merge `feat/telemetry-t1-scrape-stack` (`31b5104`) as secondary.

## Private share (not in git)

`~/nexus-private/` holds `plan/nexus-euphoria-event-plan.md`, `plan/nexus-telemetry-implementation.md`, and `db/`.

## Open questions / blockers

- `ClaimNextAvailableVPNIP` allocates 1015 addresses (`10.8.0.2`-`10.8.3.254`), while docs claim 1022.
- Real event host specs are unknown, so capacity math and 3x load test have no target yet.
- `nexus-vm` currently runs `43ed641` (`main`), not `22a9ecc` (`feat/kali-slim-and-egress`).

## Noticed, not touched

- Untracked local files in workspace: `analysis.zip`, `docs/nexus-telemetry-plan.md`, `docs/nexus-telemetry-plan.tex`.

## Don't redo

- Do not bring back Firecracker, TAP devices, or per-VM rootfs copies.
- Do not make Prometheus a cluster Service or grant it RBAC.
- Do not treat `VpnStatus.connected` as "peer exists".
- Do not claim HA; promise quotas, cold standby, and rehearsed 30-min restore.
