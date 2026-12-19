# Progress

_Rewrite this file each session. Don't let it grow forever._

## Last known state

- 2026-12-19 (telemetry bundle): scripts/export-bundle.py assembles a self-describing evidence bundle (raw events + CSV, Prometheus aggregate CSVs, report PDF/CSV, hashed manifest.json); testable offline with sample events and a stub Prometheus, verified. Pod-hours-by-challenge stays a placeholder until T2 per-pod series exist; Grafana PNGs are manual exports.

- 2026-12-19 (telemetry): pod failure reasons now flow from Kubernetes into the event log - GetPodStatus returns (phase, reason) and the reconciler emits session_failed with the reason (OOMKilled/Evicted/NodeLost/Error) in Detail; the controller takes the telemetry logger. Also added the nexus:peak_concurrency:max recording rule. Rebuild/redeploy pending (nodes unreachable from here); the full engine test suite passes.

- 2026-12-18 (engine): SpawnPod's pod-IP wait loop (90s) ran on k8sCtx()'s 30s context, so the timeout cleanup Delete executed on an expired context and silently failed - a failed env spawn left its pod running until the 3h hard ceiling (the chal-sess-4a27abeb orphan). SpawnPod now uses a 3-minute context and a deletePodBestEffort helper with its own 15s context that logs failures. Rebuild/redeploy pending (nodes unreachable from the current location).

- 2026-12-17 (4-node bring-up, in progress): the 4 event nodes are on a switch whose uplink is the college wall port; all four are headless (multi-user.target, gdm disabled) and reachable over SSH. Static addressing: nodes 172.16.9.99/.106/.98/.107 (college network, gateway 172.16.0.20 - internet verified on all 4), plus temporary 10.99.0.11-14 on the laptop-uplink subnet. Usernames differ: elish4h on node1, node2/node3/node4 on the rest; passwordless sudo is set on all. Multi-node k3s v1.37.3 is up via Ansible (playbooks in ~/nexus-private/setup-nodes/ansible): node1 control-plane, node2-4 agents, all Ready. Known quirk: k3s registered node INTERNAL-IPs on the 10.99 subnet (node-ip was pinned afterwards; node1 shows 172.16.9.99, agents need re-registration). DONE (2026-12-17): the nexus stack is deployed on node1 via the TUI installer (nexus-installer rebuilt from source), engine healthy in prod mode (nexus admin health: node_agent healthy, redis ok), and the multi-node spawn test passed - challenge test-spawn registered, session pod chal-sess-0da7ccae scheduled on node3 (worker) 1/1 Running, then terminated. Installer bugs found and fixed on the way are logged in nexus-installer/ISSUES.md. Artifact delivery also verified: the engine mounts /var/lib/nexus/artifacts/<id> as a hostPath, so node1 now NFS-exports that root and node2-4 mount it (playbook: nexus-private/setup-nodes/ansible/nfs-artifacts.yml); an env session on node3 read /artifacts/hello.txt successfully, and the localhost:5000 registry mirror from the Ansible setup worked on the worker. Web app tested and load-tested: backend now runs 4 uvicorn workers (DB_POOL_MAX 10 each), 100 concurrent connections with 0 drops at ~2700 rps; cluster capacity ~350-400 sessions (pod cap 110/node, node3 CPU-bound at 80, node2 RAM-bound at ~59 until it is replaced with a 32 GB box). Remaining: patch the noted bugs (double-spawn idempotency, orphan reaping, copy button, artifact filenames, terminal paste, installer ISSUES.md list), k3s node INTERNAL-IP re-registration before the event. Open nits from the web app test (rlabz-ctf side): artifacts are delivered under their uuid-prefixed storage name instead of the original filename, and the AttackBox web terminal does not accept paste. Also seen 2026-12-17: a double click on Start Instance spawns TWO sessions (check-then-insert race in the backend, no idempotency guard), and a failed env spawn leaves its pod running as an orphan that the cleanup controller does not reap. The UI Copy button for the target IP does nothing, and after stopping one of the duplicate instances the UI silently fell back to the other duplicate session. Needs an idempotency fix in the backend spawn path plus a re-test. VPN finding 2026-12-17: the WireGuard tunnel works (ping to pod IPs over 10.8.0.2), but TCP to challenge pods is refused from VPN clients and from other nodes' hosts, while same-user pods and the pod's own node work. nexus-prod-isolate allows ingress from ipBlock 10.8.0.0/22, so this needs an isolation-matrix re-test on the cluster (a SYN observed on node4 had source 10.42.0.0 instead of 10.8.0.2, which looks wrong). Fixed same day: flannel's masquerade rewrote VPN traffic to 10.42.0.0 (flannel.1's address); a RETURN rule for 10.8.0.0/22 -> 10.42.0.0/16 in FLANNEL-POSTRTG plus a 10.8.0.0/22 via 172.16.9.99 return route on node2-4 made curl from the VPN client work. Persisted by nexus-private/setup-nodes/ansible/vpn-routing-persist.yml. Also: participants must disable Cloudflare WARP before connecting to the VPN (noted in docs/event-hardware-bringup.md). Details: docs/event-hardware-bringup.md and ~/nexus-private/setup-nodes/setup.md. Judge0 is stopped on the dev host (D-022 in rlabz-ctf).

- 2026-12-14 (API auth): the VM was serving the engine API unauthenticated (`NEXUS_API_KEY` empty everywhere). `EnsureAPIKey` now generates and persists a key at startup (D-037); the VM, Prometheus api-key and rlabz `.env` share the new key (never printed), backend and monitoring verified against it.

- 2026-12-14 (isolation matrix): same-user pods reach each other, cross-user traffic is blocked both ways, AttackBox internet works, and the wg0 host IP is unreachable. Two findings fixed (D-036): the AttackBox could reach the k3s API through the DNAT-ed Service IP (10.43.0.1 -> node:6443), and ipset/grant entries leaked when a session ended while the node agent was down. Both re-verified on the VM after deploying the rebuilt engine.

- 2026-12-14 (prod-mode readiness, this session): mTLS is live on nexus-vm - CA + agent server cert (SAN localhost/127.0.0.1) + engine client cert in /etc/nexus, agent `NODE_AGENT_INSECURE=false`, engine `NEXUS_NODE_AGENT_INSECURE=false`, cluster health reports node_agent healthy. Gotcha: systemd `EnvironmentFile=` overrides drop-in `Environment=`, so insecure had to be flipped in engine.env itself. Redis was migrated from an anonymous-volume container to `/var/lib/nexus/redis` with `--appendonly yes`; all 45 keys restored (the old volume `bed6187f` is kept as a backup). Monitoring now runs on the VM: kubectl proxy unit, kube-state-metrics, Prometheus (30d/2GB), node_exporter and Grafana; all four scrape targets up, the 5 recording/alert rules loaded, and Grafana serves its provisioned Prometheus datasource plus the 20-panel dashboard (query through Grafana verified). Admin password lives only in the container env (GF_SECURITY_ADMIN_PASSWORD); read it with nerdctl exec nexus-grafana env. Installer hardened against real-host failures (D-035), `go build`/`go vet` green. Engine and agent are now in prod mode on nexus-vm and the e2e passed: challenge session (pod + per-user policy + grant), AttackBox env session (1/1 Running), terminate, then 0 session keys, 0 active sessions, per-user policy released; telemetry events written for both. Found and fixed a real leak: grant records survived a terminate when the node agent was down - the rebuilt engine is deployed on the VM (backup: /usr/local/bin/nexus-engine.bak-*) and the fix was re-verified with the agent stopped. Remaining: deploy/monitoring has no grafana provisioning files (Grafana is not deployed); the installer maps registry auth type from the registry choice (non-local types are untested); rlabz-ctf must always send vpn_ip or prod spawns 400.

- 2026-12-13 (latest): AttackBox image fix: nmap file capabilities stripped in deploy/kali-slim/Dockerfile (D-034) - a pod that keeps only NET_RAW could not execve the capped binary. Image rebuilt and imported into nexus-vm containerd (sha256:1a2494f9…) - verified in a pod with the AttackBox security context: nmap SYN scan works. Pod CIDR capacity: node keeps 10.42.0.0/24 (~254 IPs). k3s v1.35 exposes no node-cidr-mask-size flag (the cloud-controller-manager rejects it and the server exits), so the /22 idea was reverted - capacity for the event comes from running multiple nodes (4 x /24 = ~1000 pod IPs).

- 2026-12-13 (deployed): nexus-vm now runs the rebuilt nexus-engine (v0.1.2 with D-030/D-031) and the prod network policies are applied (`nexus-env-internet` internet-only with cluster/VPN/link-local exclusions, `nexus-challenge-internet` created). Verified live: service active, /metrics 200, policy YAML shows the ipBlock exclusions, binary contains the per-user policy code.

- 2026-12-13 (later): per-user network isolation (D-031): the engine now creates/deletes a `nexus-user-<id>` NetworkPolicy so one participant's AttackBox reaches only that participant's challenge pods on the pod network. Unit tests cover the name sanitisation and the same-user selectors.

- 2026-12-13: AttackBox isolation hardening (D-030): pods get no service account token, seccomp RuntimeDefault, all capabilities dropped except NET_RAW (env) / NET_RAW+NET_BIND_SERVICE (challenge); env-pod egress is internet-only (cluster, VPN and link-local ranges excluded). Note: `deploy/kali-slim/Dockerfile` already installs nmap/dnsutils/netcat/sqlmap/gobuster/john - if nmap is missing on a box, that node is running a stale `nexus-kali-slim:latest` and needs a rebuild/load.

2026-12-12: `main` is at `0b28584`. Merged since the last update:
capacity-guard admin APIs (MR !16: `GET/PUT /api/v1/admin/cluster/quotas`,
`PUT .../limitrange/:name`, env-pod settings in admin config) and node image
listing (MR !18: `GET /api/v1/admin/cluster/images`). `feat/registry-inventory-api`
(MR !17, real registry inventory) is still open.
`nexus-vm` (192.168.122.125) runs a `main` engine build on single-node k3s with
the local registry (`:5000`) and WireGuard (`wg0`, `:51820`). After its reboot
on 2026-12-08, `wg0.conf` had an empty `[Peer]` block that stopped wg-quick, and
the node agent needed `CAP_NET_RAW` on top of `CAP_NET_ADMIN` for ipset-based
user isolation - both fixed on the VM.

## Current task

- Goal (current focus): **prod-mode readiness on `nexus-vm`** - run the
  engine with `NEXUS_MODE=prod` and prove the full session lifecycle works:
  mTLS between engine and node agent, prod network policy applied, persistent
  Redis, quotas/LimitRange, monitoring stack, telemetry export, e2e session.
- Excluded from this goal: the load test (comes later, on the multi-node
  cluster).
- In scope (files/dirs): `.continuity/PROGRESS.md`, `.continuity/DECISIONS.md`,
  `nexus-vm` deployment (`/etc/nexus`, k3s policies, Redis container),
  `deploy/` config (setup.sh is `stable`: changes need a DECISIONS entry).
- Out of scope: web-app/user/grading logic (lives in `rlabz-ctf`).
- Done when: an e2e challenge session + AttackBox + terminal runs on
  `nexus-vm` in prod mode, telemetry exports, and no grants/IPs/peers leak
  after termination.
- Status 2026-12-14: mTLS, persistent Redis, monitoring and installer
  hardening are done; remaining: flip `NEXUS_MODE=prod` on nexus-vm, restart,
  and run the e2e session + cleanup check.
- Next after this: multi-node k3s on the college's 4 x 32 GB nodes for
  Euphoria (29-30 January 2027, 200+ participants), then the 3x load test and
  runbook. Nodes are physically accessible only until 2026-12-17 (user back
  2027-01-03); the wired college uplink serves no DHCP, so testing runs on a
  laptop uplink (10.99.0.1/24, shared mode). Details:
  `docs/event-hardware-bringup.md` and `~/nexus-private/setup-nodes/setup.md`.
- Event stack is CTF-only: no Judge0 on the event nodes (D-022 in
  `rlabz-ctf`), so capacity math counts challenge + AttackBox pods only.

## Retest when back on the nodes (after the patch round, 2026-12-19)

1. Rebuild the installer from source (`cd nexus-installer && go build -o nexus-installer .`), reinstall on node1, rerun it: verifies rerun idempotency (ISSUES #5) and that the monitoring-dir fix and restorecon guard hold.
2. Deploy the rebuilt engine from this branch to node1, then force a failed spawn (env session with a bogus image): the pod must be DELETED after the 90s timeout, not left running (I-002 fix, cae0ac6).
3. `nexus-installer --non-interactive --mode prod --redis nerdctl --registry local` on a node: the headless mode end to end (ISSUES #1).
4. Rebuild the CLI, then `nexus challenge register --dockerfile <path under ~>` from node1: it should stage into /tmp/nexus-build-<name> and build (ISSUES #15).
5. rlabz-ctf: rebuild the backend container, double-click Start Instance: exactly ONE session (I-001). `npm run build` the frontend, then browser-check copy button on http, Ctrl+Shift+V paste, original artifact filename (I-003/4/5; the startup migration renames plans.png).
6. Telemetry remainder (paused 2026-12-19 until all nodes are online): T2 cAdvisor scrape job in deploy/monitoring/prometheus.yml, T3 node-agent /metrics endpoint (host stats + WireGuard peer rx/tx), T5 summary dashboard panels. The export bundle (scripts/export-bundle.py) and the peak-concurrency rule are already in.
7. Merge PR https://github.com/abhi-vmlinuz/nexus-framework/pull/2 once the above passes.

## Next up

1. Multi-node k3s: `registries.yaml` mirror on every node, shared artifact
   storage (NFS or sync), then join 4 x 32 GB nodes.
2. Run the 3x peak load test on that hardware and write the runbook.
3. Merge MR !17 (registry inventory) when reviewed.

## Private share (not in git)

`~/nexus-private/` holds `plan/nexus-euphoria-event-plan.md`, `plan/nexus-telemetry-implementation.md`, and `db/`.

## Open questions / blockers

- Host specs confirmed (2026-12-12): 4 × 32 GB nodes. Capacity math and the 3x load test can target this.
- `nexus-vm` Redis container (`nexus-redis`) runs with `appendonly no`; fresh installs via `setup.sh`/`nexus-installer` use `--appendonly yes --save "60 1000"`.

## Noticed, not touched

- Untracked local files in workspace: `analysis.zip`, `docs/nexus-telemetry-plan.md`, `docs/nexus-telemetry-plan.tex`.

## Don't redo

- Do not bring back Firecracker, TAP devices, or per-VM rootfs copies.
- Do not put web-app/user/grading APIs in `nexus-framework`.
- Do not make Prometheus a cluster Service or grant it RBAC.
- Do not claim HA; promise quotas, cold standby, and rehearsed 30-min restore.
