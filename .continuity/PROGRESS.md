# Progress

_Rewrite this file each session. Don't let it grow forever._

## Last known state

2026-11-27:
- **MR `!8`** (`feat/attackbox-env-session` → `main`) is **MERGED** (`43ed641` on `origin/main` and `github/main`).
- Current branch `feat/kali-slim-and-egress` (`22a9ecc`, pushed to `origin`, no MR yet) adds per-challenge `internet_allowed` egress opt-in (`nexus-internet=true` label + `nexus-challenge-internet` NetworkPolicy in `deploy/network-policy-prod.yaml`, **D-026**).
- `nexus-vm` (`:8081`) was upgraded to the `43ed641` binary (`NEXUS_MAX_SESSIONS=250`, `NEXUS_ARTIFACT_ROOT=/var/lib/nexus/artifacts`), `deploy/resource-quota.yaml` and `deploy/network-policy-prod.yaml` (2-doc version) were applied, and `nexus-kali-slim:latest` (`cb39b8a84702`, 879.8 MiB) is loaded in `k8s.io` containerd on `nexus-vm`.

## Current task

- Goal: finish December P1/P2 hardening (`nexus-kali-slim` live switch + per-challenge `internet_allowed` egress).
- In scope (files/dirs): `deploy/network-policy-prod.yaml`, `nexus-engine/internal/state/redis.go`, `nexus-engine/internal/api/challenges.go`, `nexus-engine/internal/k8s/client.go`, `nexus-engine/internal/api/sessions.go`, `.continuity/`.
- Out of scope: telemetry T1 MR (`feat/telemetry-t1-scrape-stack`), multi-tenancy/HA.
- Done when: `nexus-vm` switches `NEXUS_ENV_IMAGE=nexus-kali-slim:latest`, `internet_allowed` is tested live on `nexus-vm`, and `feat/kali-slim-and-egress` is merged via MR.

## Last session

- Merged **MR `!8`** (`43ed641`) with capacity guards (`LimitRange`/`ResourceQuota`/`NEXUS_MAX_SESSIONS`), VPN lifecycle fixes (**D-025**), and `deploy/kali-slim/Dockerfile`.
- Verified live on `nexus-vm`: AttackBox env pod + read-only `/artifacts/readme.txt` mount + `wget` to challenge pod (`10.42.0.9:8080`) + clean teardown on `X`; challenge pod default-deny egress (`EGRESS_BLOCKED_OK`, DNS works); `NEXUS_MAX_SESSIONS=1` returning `429 GLOBAL_SESSION_LIMIT_REACHED`.
- Implemented per-challenge `internet_allowed` (**D-026**) on `feat/kali-slim-and-egress`; verified `go build ./...`, `go vet ./...`, `go test ./...`, and `yaml.safe_load_all` (3 policies).
- Loaded `nexus-kali-slim:latest` (`cb39b8a84702`) into `k8s.io` containerd on `nexus-vm`.

## Next up

1. On `nexus-vm`, switch `NEXUS_ENV_IMAGE=nexus-kali-slim:latest` in `/etc/systemd/system/nexus-engine.service.d/attackbox.conf`, restart `nexus-engine`, and verify the Kali AttackBox in the browser.
2. Open MR for `feat/kali-slim-and-egress` → `main` (and verify `internet_allowed=true` egress live if needed).
3. Run 3× peak load test once real event host specs are known, then open/merge `feat/telemetry-t1-scrape-stack` (`31b5104`).

## Private share (not in git)

`~/nexus-private/` holds `plan/nexus-euphoria-event-plan.md`, `plan/nexus-telemetry-implementation.md`, and `db/`.

## Open questions / blockers

- `ClaimNextAvailableVPNIP` allocates 1015 addresses (`10.8.0.2`–`10.8.3.254`), while docs claim 1022.
- Real event host specs are unknown, so capacity math and 3× load test have no target yet.
- `nexus-vm` currently runs `43ed641` (`main`), not `22a9ecc` (`feat/kali-slim-and-egress`).

## Noticed, not touched

- Untracked local files in workspace: `analysis.zip`, `docs/nexus-telemetry-plan.md`, `docs/nexus-telemetry-plan.tex`.

## Don't redo

- Do not bring back Firecracker, TAP devices, or per-VM rootfs copies.
- Do not make Prometheus a cluster Service or grant it RBAC.
- Do not treat `VpnStatus.connected` as "peer exists".
- Do not claim HA; promise quotas, cold standby, and rehearsed 30-min restore.
