# Progress

_Rewrite this file each session. Don't let it grow forever._

## Last known state

- 2026-12-21: patch round complete, everything pushed. nexus-framework work is on branch `event-prep-fixes` (PR #2, https://github.com/abhi-vmlinuz/nexus-framework/pull/2); rlabz-ctf fixes are on `feat/teams-ui` (origin is `abhi-vmlinuz/test-repo`, PR #27). No node access until the user is back at college (~2027-01-03; Euphoria is 29-30 Jan 2027).
- 2026-12-17 (cluster deploy, verified): 4-node k3s v1.37.3, all Ready (node1 control-plane). Nodes on one switch, uplink = node4's wall port (IT allows multiple MACs), headless boot (multi-user.target, gdm disabled), passwordless sudo on all. Addresses 172.16.9.99/.106/.98/.107 (gateway 172.16.0.20, DNS 172.16.6.1) plus temporary 10.99.0.11-14 on the laptop-uplink subnet. Usernames differ: elish4h on node1, node2/node3/node4 elsewhere.
- node1 runs the whole stack: nexus-engine (prod, healthy), nexus-node-agent, wg0 VPN, local registry :5000, nexus-redis, Prometheus/Grafana/node-exporter/kube-state-metrics, NFS export of /var/lib/nexus/artifacts. Challenge + AttackBox spawns on workers, terminal and artifact delivery verified. Web platform (rlabz-ctf) on node1: backend :4000 (4 uvicorn workers), frontend :80, postgres.
- Capacity measured: ~350-400 concurrent sessions (110 pod cap/node; node3 CPU-bound ~80, node2 RAM-bound ~59). Web backend holds 100 concurrent connections at ~2700 rps.

## Retest when back on the nodes

1. Rebuild the installer from source (`cd nexus-installer && go build -o nexus-installer .`), reinstall on node1, rerun it: verifies rerun idempotency (ISSUES #5) and that the monitoring-dir fix and restorecon guard hold.
2. Deploy the rebuilt engine from this branch to node1, then force a failed spawn (env session with a bogus image): the pod must be DELETED after the 90s timeout, not left running (cae0ac6).
3. `nexus-installer --non-interactive --mode prod --redis nerdctl --registry local` on a node: headless mode end to end (ISSUES #1).
4. Rebuild the CLI, then `nexus challenge register --dockerfile <path under ~>` from node1: it should stage into /tmp/nexus-build-<name> and build (ISSUES #15).
5. rlabz-ctf: rebuild the backend container, double-click Start Instance: exactly ONE session. `npm run build` the frontend, then browser-check: copy button on http, Ctrl+Shift+V paste, original artifact filename (the startup migration renames the old uuid-prefixed files).
6. Telemetry remainder (paused until all nodes are online): T2 cAdvisor scrape job in deploy/monitoring/prometheus.yml, T3 node-agent /metrics endpoint (host stats + WireGuard peer rx/tx), T5 summary dashboard panels. Already in: scripts/export-bundle.py, peak-concurrency rule (D-040), pod failure reasons in session_failed events.
7. Merge PR #2 once the above passes.

## Notes and edge cases

- **k3s INTERNAL-IP quirk**: node2-4 registered their 10.99.x addresses before `node-ip` was pinned. Before removing the 10.99 addresses, re-register the agents (delete the node object or wipe the agent state dir, rejoin with node-ip in /etc/rancher/k3s/config.yaml). The cluster is healthy as-is - do not destabilize it without a reason.
- **node2 has only 14.8 GB RAM** (others 30 GB). Replacing it with a 32 GB box adds ~50 sessions.
- **VPN clients must disable Cloudflare WARP** or TCP to pods is refused (ping still works - deceiving). Routing is persisted by `~/nexus-private/setup-nodes/ansible/vpn-routing-persist.yml` (flannel no-masq rule on node1 + return routes on node2-4); without it a reboot breaks the VPN path.
- **DNS**: ask campus IT for an A record for the web app (docs/event-hardware-bringup.md, "Before the event").
- **Pre-pull all event images on every node** (`pull-images.yml`) or a first spawn can exceed the 90s pod-IP timeout and fail with 503.
- **The installer binary is gitignored - always rebuild it from source before deploying.** A stale local binary caused a day of confusing failures (ISSUES #11).
- `deploy/setup.sh` and the TUI installer must stay at parity (D-035, D-038, D-039).
- The Euphoria report template is at `~/Rajagiri/EUPHORIA/report` (`euphoria-report.tex`, `event-data.tex`, `dump-event-data.py`); the location is also stored in the memory MCP. `texlive-rsfs` is installed on the laptop.
- **Packaging (later, with ship)**: when ship packages Nexus into deb/rpm, the packages put binaries in /usr/bin/<name>. The systemd units owned by nexus-installer (SetupServices in nexus-installer/internal/installer.go) currently hardcode ExecStart=/usr/local/bin/nexus-engine and /usr/local/bin/nexus-node-agent - they MUST point at the canonical packaged path (/usr/bin/...) or the service runs the stale loose copy. Decide the canonical path before enabling [package].formats in ship.toml. Also: ship only packages binaries + discovered completions/man (no systemd units, no config, no maintainer scripts, minisign signing only), and prerelease versions like 0.1.3-beta are not valid deb/rpm versions yet - package stable releases only.
- Root Makefile is the developer entry point: `make help` lists targets (build, test, vet, fmt, check, install, uninstall, release, clean). `make check` = vet + test across all four components. Build outputs are the gitignored paths `nexus-engine/nexus-engine`, `nexus-cli/nexus`, `nexus-installer/nexus-installer`, `nexus-node-agent/target/release/nexus-node-agent`.
- Node notes: `~/nexus-private/setup-nodes/setup.md`; event docs: `docs/event-hardware-bringup.md`.

## Next up

1. Work through the retest list above, then merge PR #2.
2. After merge: final load test on the hardware and write the runbook.
3. Event prep: DNS record, image pre-pull, node2 upgrade if a 32 GB box turns up.

## Private share (not in git)

`~/nexus-private/` holds `plan/nexus-euphoria-event-plan.md`, `plan/nexus-telemetry-implementation.md`, and `db/`.

## Open questions / blockers

- No node access until the user returns to college: everything above that needs hardware is blocked on that.
- `nexus-vm` Redis container (`nexus-redis`) runs with `appendonly no`; fresh installs use `--appendonly yes --save "60 1000"`.

## Noticed, not touched

- Untracked local files: `analysis.zip`, `docs/nexus-telemetry-plan.md`, `docs/nexus-telemetry-plan.tex` (user asked to leave them uncommitted).
- `nexus-vm` (192.168.122.125) is the dev test bed and is a different machine from the 4-node cluster - don't confuse them.

## Don't redo

- Do not bring back Firecracker, TAP devices, or per-VM rootfs copies.
- Do not put web-app/user/grading APIs in `nexus-framework`.
- Do not make Prometheus a cluster Service or grant it RBAC.
- Do not claim HA; promise quotas, cold standby, and rehearsed 30-min restore.
- Do not push `main` directly - the work goes through `event-prep-fixes` / PR #2.
- Do not re-run the old installer binary without rebuilding it from source first.
