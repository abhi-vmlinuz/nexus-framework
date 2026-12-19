# Nexus Engine - Technical Report (running draft)

> Living document. Every session appends verified facts here; the final
> formatted report (LaTeX/PDF, Rajagiri branding) is generated from it later.
> Only verified claims belong here - no plans dressed as results.

## 1. What nexus-engine is

nexus-engine is the control plane of the Nexus execution plane (Go, Gin,
listening on `:8081`). It owns the lifecycle of per-participant environments
for hacking events:

- keeps the desired state (sessions, challenges, VPN allocations, network
  grants) in Redis,
- creates and destroys challenge / AttackBox pods in the `nexus-challenges`
  namespace through client-go,
- delegates every privileged host operation (WireGuard peers, ipset, iptables)
  to `nexus-node-agent` over gRPC,
- runs a reconciliation loop that converges desired and actual state,
- exposes a REST API consumed by `nexus-cli` and the `rlabz-ctf` web backend,
- records competition telemetry as JSONL events.

The web product (identity, scoring, leaderboard UI) lives in `rlabz-ctf`;
nexus-engine never absorbs it (repo VISION, non-goals).

## 2. Internal architecture

| Package | Responsibility |
|---|---|
| `cmd` | entrypoint: config -> Redis -> k8s -> node agent -> controller -> telemetry -> VPN reconciler -> HTTP |
| `internal/api` | every HTTP route: challenges, sessions, env (AttackBox), terminal WebSocket, files/exec, admin, VPN, metrics, telemetry export |
| `internal/controller` | worker-pool reconciler: bootstrap, periodic scan, orphan-pod cleanup, grant pruning, VPN peer reconcile |
| `internal/state` | Redis schema and invariants (session, challenge, grants, VPN configs, IP pool) |
| `internal/k8s` | pod orchestration, NetworkPolicy creation, exec/PTY, WS proxy |
| `internal/nodeagent` | gRPC client (mTLS in prod) to the node agent |
| `internal/registry` | image build/push helpers |
| `internal/telemetry` | buffered JSONL event log |
| `internal/config` | env-based configuration with defaults |

Redis key schema (`internal/state/redis.go`): `session:<id>` (+ `:desired`,
`:observed`), `challenge:<id>`, `active_sessions`, `user_sessions:<uid>`,
`grant:pod:<ip>`, `vpn:<uid>`, `vpn_ips` (10.8.0.0/22 pool).

## 3. Current deployment (test host)

| Item | Value (verified 2026-12-14) |
|---|---|
| Host | `nexus-vm` / `nexus-server` at 192.168.122.125 |
| OS / kernel | Ubuntu 26.04.1 LTS |
| Orchestrator | single-node k3s v1.35.5+k3s1, containerd 2.2.3-k3s1 |
| Engine | v0.1.2 (rebuilt during this session), systemd `nexus-engine`, mode **prod** |
| Node agent | `nexus-node-agent` on 127.0.0.1:50051, mTLS, mode prod |
| State store | Redis 7-alpine in k3s containerd, AOF on, `/var/lib/nexus/redis`, bound 127.0.0.1 |
| Registry | local `registry:2` on :5000 (host container) |
| VPN | WireGuard `wg0` :51820, pool 10.8.0.0/22 |

## 4. Production-mode readiness (2026-12-14 session)

`NEXUS_MODE=prod` changes: Gin release mode, `vpn_ip` required on challenge
spawns (`400 VPN_IP_REQUIRED`), fatal config-persist errors, mTLS by default,
and the prod network-policy set instead of allow-all.

Verified in this session:

1. **mTLS** - RSA-4096 CA, agent server cert (SAN `DNS:localhost, IP:127.0.0.1`),
   engine client cert (clientAuth EKU). `/api/v1/admin/cluster/health` reports
   `node_agent: healthy` with `insecure=false`.
   Gotcha: systemd `EnvironmentFile=` overrides drop-in `Environment=`, so the
   insecure flag had to be flipped in `engine.env` itself.
2. **Persistent Redis** - migrated from an anonymous-volume container without
   persistence to `--appendonly yes` on a host volume; 45 existing keys
   (30 challenges, VPN state) preserved.
3. **Monitoring** - Prometheus 2.54.1 (30d/2GB), node_exporter 1.8.2,
   kube-state-metrics, kubectl-proxy unit and Grafana 11.2.0 (Prometheus
   datasource + 20-panel dashboard). All four scrape targets `up`, 5
   recording/alert rules loaded, Grafana query path verified.
4. **Session lifecycle e2e** - challenge session: pod + per-user policy +
   grant -> terminate -> 0 session keys, 0 active sessions, policy released.
   AttackBox env session: `1/1 Running` -> terminated.
5. **Telemetry** - `session_created`, `session_ready`, `session_expired`
   events written for both session types; Prometheus exposes
   `nexus_session_create_total`, `nexus_active_sessions`,
   `nexus_vpn_ips_used`, `nexus_reconcile_cycles_total`.

## 5. Isolation model and its verified matrix

Three layers: per-user NetworkPolicy (D-031), prod network policies (D-030,
D-033), and host-level ipset/iptables enforced by the node agent.

Measured pod-to-pod matrix (env pods, two users):

| Probe | Result |
|---|---|
| same user pod -> pod (:8000) | **200 allowed** |
| cross user, both directions | **blocked** |
| AttackBox -> internet | **200 allowed** |
| AttackBox -> host wg0 IP | **blocked** |
| AttackBox -> k3s API service (10.43.0.1:443) | **was OPEN, now blocked** |

## 6. Bugs found and fixed (with evidence)

### 6.1 Grant records leaked on agent-down termination (engine)
`DeleteGrant` lived inside the "agent available" block, so a terminate while
the node agent was down left `grant:pod:<ip>` in Redis forever.
Fix: delete independently; then (D-036) keep the grant until
`RevokePodAccess` succeeds and retry from the controller.
Verified live: with the agent stopped, the grant is retained; on restart the
log shows `pruned stale grant for pod 10.42.0.13` and the ipset entry is gone.

### 6.2 AttackBox could reach the k3s API (policy, D-036)
Egress policy is evaluated after kube-proxy DNATs a Service IP to the node
address, so excluding only `10.43.0.0/16` left `10.43.0.1:443` reachable.
Fix: exclude every private range in env-pod egress.
Verified: API and node ports BLOCKED, internet still 200.

### 6.3 Installer hardening (D-035)
The TUI installer (13 phases: packages, k3s, nerdctl, registry, Redis,
WireGuard, binaries, mTLS, config, services, monitoring, policies, shell
completion) had real-host bugs: k3s installed without sudo and without an
API-readiness wait, containerd socket permissions reverting on restart,
missing registry data volume and `registries.yaml` mirror, Redis exposed on
all interfaces, mTLS SANs missing `127.0.0.1` (Go TLS verification would fail),
missing `CAP_NET_RAW`, prod policies weaker than `deploy/network-policy-prod.yaml`,
API-key rotation on re-install, registry passwords in a world-readable log, and
a stdout/stderr data race. All fixed; `go build`/`go vet` clean.

### 6.4 Engine API ran without authentication
`NEXUS_API_KEY` was empty in `engine.env` and the rlabz `.env`, so
`RequireAPIKey` disabled auth on a port bound to `0.0.0.0:8081`: admin
endpoints answered 200 with no header, and `/vpn/config` would hand out VPN
private keys to anyone on the LAN.
Fix (D-037): `config.EnsureAPIKey()` runs at startup, generates a 32-byte hex
key when missing, and rewrites `engine.env` preserving every other line. In
prod mode a key that cannot be persisted is fatal. Unit tests cover generation,
preservation of unmanaged settings, existing keys and a missing file.
Verified on the VM: 401 without the key, 401 with a wrong one, 200 with the
real one; the rlabz backend and Prometheus were aligned to the same key
(backend 200 with it, 401 without; all scrape targets up).

The key is a shared secret: the engine compares the `Authorization: Bearer`
header against its copy on every request, and each client must send the same
value. It is not exchanged with the webapp at runtime.

| Copy | Holder |
|---|---|
| `/etc/nexus/engine.env` (VM) | engine (verifier) |
| `rlabz-ctf/.env` -> backend container | web app client |
| `/etc/nexus/monitoring/api-key` (VM) | Prometheus |
| `~/.config/nexus/config.json` | `nexus` CLI |

Rotation procedure (do it in one step; clients 401 until updated):

1. Set the new key in `/etc/nexus/engine.env` and restart `nexus-engine`.
2. Write it to `/etc/nexus/monitoring/api-key` (0600) and restart
   `nexus-prometheus` (it reads the file per scrape, restart makes it
   immediate).
3. Put it in `rlabz-ctf/.env` and
   `docker compose up -d --no-deps --force-recreate backend`.
4. Update `~/.config/nexus/config.json` for the CLI.
5. Verify: no auth -> 401, real key -> 200, backend with key -> 200,
   Prometheus targets `up`.

Failure mode to know: deleting the `NEXUS_API_KEY=` line makes the engine
generate a fresh key on the next restart, and every client keeps the old one
until updated - the webapp then fails spawns with `Nexus error: unauthorized`.

## 7. Telemetry and reporting pipeline

- Engine events: `/var/lib/nexus/events.jsonl` (JSONL, 0600, batched 1s/50).
  Types: session_created/ready/failed/expired, terminal_connected/disconnected,
  vpn_claimed/handshake_seen/exhausted, reconcile_repair.
  Fields: ts, type, session_type, user_id, session_id, challenge_id,
  duration_ms, rx_bytes, tx_bytes, status, detail.
- Export: `GET /api/v1/admin/telemetry/export?format=json|csv&from=&to=&type=`.
  Known gap: the CSV drops session_type, rx/tx bytes and detail.
- Prometheus `/metrics` (scraped, 30d retention) for time series and the
  Grafana dashboard.
- rlabz-ctf session history API + CSV for web-side usage records.

## 8. Known weaknesses / next

- Engine test coverage: api 13.6%, controller 13.1%, k8s 10.4%, state 2.2%,
  telemetry 78.4% (`go test -race ./...` passes).
- Node-agent proto is frozen; no ipset-listing RPC exists, so entries without
  a grant record cannot be reconciled by the engine.
- Multi-node k3s (4 x 32 GB event nodes): registries.yaml mirror on every
  node, shared artifact storage, then the load test and runbook.
- Registry auth for non-local registry types is untested (GHCR test pending).
