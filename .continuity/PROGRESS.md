# Progress

_Rewrite this file each session. Don't let it grow forever._

## Last known state

2026-12-02: capacity-guard admin APIs on `feat/admin-capacity-apis` (MR !16,
unmerged): `GET/PUT /api/v1/admin/cluster/quotas`, `PUT .../limitrange/:name`,
env-pod settings in admin config, configurable `NEXUS_CONFIG_PATH`. 6 new
tests, full suite passes.

2026-12-01:
- `main` is at `6824ed5` with **MR `!9`**, **MR `!10`**, **MR `!11`**, **MR `!12`**, **MR `!13`**, and **MR `!14`** all **MERGED**:
  - **MR `!9`**: per-challenge `internet_allowed` egress (`nexus-internet=true` + `nexus-challenge-internet`, **D-026**).
  - **MR `!10` / `!11`**: idempotent WireGuard reconciliation (`StartVPNReconciler` 60s + startup), section-aware `wg0.conf` parser (`0600`), rotated/conflicting pubkey cleanup, mutex-cached `getServerPubKey`, `MTU = 1380`, `last_handshake_unix` + `handshake_age_seconds` in `/api/v1/vpn/status` (**D-027**).
  - **MR `!12`**: hardened `deploy/setup.sh` and `nexus-installer/internal/installer.go` with AttackBox env vars, `/var/lib/nexus/artifacts`, `LimitRange`/`ResourceQuota` (`250` pods), 3-policy prod NetworkPolicy, and default-route `wg0` NAT interface detection (**D-028**).
  - **MR `!13`**: ported T1 monitoring stack (`Prometheus` 30d/2GB retention, `node_exporter`, `kubectl-proxy`, `kube-state-metrics` `runAsNonRoot`, Grafana dashboard), buffered `events.jsonl` (1s/50-event batching), `session_type="env"|"challenge"` labels, `terminal_connected`/`terminal_disconnected` events, and `nexus_vpn_active_handshakes` + `vpn_handshake_seen` (**D-029**).
  - **MR `!14`**: pure execution-plane admin atomic ops (`by-user`, `by-challenge`, `purge-all`, `?type=env|challenge`, pod logs/delete, admin VPN revoke/resync/reconcile, `max_global_sessions` + `spawns_paused` in `/api/v1/admin/config`).
- `nexus-vm` (`192.168.122.125:8081`, `mode=dev`) has `wg0` (`51820`), `nexus-kali-slim:latest`, `kubectl-proxy`, `kube-state-metrics`, `nexus-prometheus` (`30d`), and `nexus-node-exporter` running; all 4 Prometheus scrape targets verified `up`. (Engine binary on `nexus-vm` needs rebuild/install from `6824ed5` to pick up **MR `!14`**.)

## Current task

- Goal: deploy `6824ed5` to `nexus-vm`, run E2E + `mode=prod` rehearsal before UI rewrite, 3x load test, and final runbook.
- In scope (files/dirs): `.continuity/PROGRESS.md`, `nexus-vm` deployment & verification.
- Out of scope: web-app/user/grading logic (lives in `rlabz-ctf`).
- Done when: `nexus-vm` runs `6824ed5`, E2E + `mode=prod` checks pass, 3x load test passes on event host specs, and final runbook + post-event DuckDB report script are ready.

## Next up

1. Deploy `6824ed5` (`nexus-engine`) to `nexus-vm` and run `rlabz-ctf/deploy/e2e-verify.sh` + admin atomic ops smoke tests.
2. Rehearse `mode=prod` on `nexus-vm` (`NEXUS_API_KEY`, mTLS, 3-policy NetworkPolicy, `LimitRange`/`ResourceQuota`).
3. Run 3x peak load test once real event host specs are known, then finalize runbook + offline DuckDB/Python post-event report script.

## Private share (not in git)

`~/nexus-private/` holds `plan/nexus-euphoria-event-plan.md`, `plan/nexus-telemetry-implementation.md`, and `db/`.

## Open questions / blockers

- Real event host specs are unknown, so capacity math and 3x load test have no target yet.
- `nexus-vm` Redis container (`nexus-redis`) runs with `appendonly no`; fresh installs via `setup.sh`/`nexus-installer` use `--appendonly yes --save "60 1000"`.

## Noticed, not touched

- Untracked local files in workspace: `analysis.zip`, `docs/nexus-telemetry-plan.md`, `docs/nexus-telemetry-plan.tex`.

## Don't redo

- Do not bring back Firecracker, TAP devices, or per-VM rootfs copies.
- Do not put web-app/user/grading APIs in `nexus-framework`.
- Do not make Prometheus a cluster Service or grant it RBAC.
- Do not claim HA; promise quotas, cold standby, and rehearsed 30-min restore.
