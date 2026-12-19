# Decisions

Append-only. Newest at the bottom. Don't edit old entries; supersede them with a new one.

## D-001: Pods, not microVMs
- Date: 2026-11-22
- Chose: k3s pods for every session, including the browser AttackBox.
- Over: Firecracker microVMs with a per-VM copy of a 1-2 GB rootfs and TAP devices, which the prototype used.
- Because: the rootfs copy is per-session cost that pods do not pay, pods start in a couple of seconds once the image is cached, and the networking model is the same one the rest of the platform already uses.
- Revisit if: we need a kernel boundary between participants rather than a container one.

## D-002: Monitoring is host-level, scraped through a loopback proxy
- Date: 2026-11-22
- Chose: Prometheus, Grafana and kube-state-metrics run under nerdctl on the host network, alongside Redis and the registry. Cluster metrics are scraped through `kubectl proxy` on `127.0.0.1:8001` using the admin kubeconfig.
- Over: an in-cluster Prometheus with a ServiceAccount, RBAC, NodePort or kubelet TLS.
- Because: one host, one operator, and an event deadline. The in-cluster path needs three pieces of cluster security configuration to do what one proxy does, and none of it survives the host dying anyway.
- Revisit if: there is a second node, or Prometheus needs to outlive a k3s restart.

## D-003: WireGuard stays, and pods are never exposed directly
- Date: 2026-11-22
- Chose: keep the existing WireGuard design, hardened, and never hand out a public address per pod.
- Over: renting public IPv4 per session, or putting an HTTP reverse proxy in front of challenges.
- Because: a few hundred public addresses is not affordable or defensible, and directly exposing a participant-controlled container is a liability. The VPN model also matches what participants already know.
- Revisit if: a challenge genuinely needs to be reachable from outside the VPN.

## D-004: No HA for the December event
- Date: 2026-11-22
- Chose: keep the single-host design and answer resilience with quotas, a session cap, pre-pulled images, a cold standby and a rehearsed restore.
- Over: making the VPN endpoint, node agent, pod routing and Redis highly available.
- Because: all four are single-host by construction, so HA is a rewrite rather than a change, and a rehearsed 30-minute restore is a promise that can actually be kept.
- Revisit if: the event moves to multi-node, which also unblocks D-002.

## D-005: The node agent's handshake window is the definition of "connected"
- Date: 2026-11-22
- Chose: report a participant as connected only when the node agent saw a handshake inside its 180-second window.
- Over: treating "the peer appears in the WireGuard dump" as connected, which is what the engine does now.
- Because: a peer that exists but never handshakes is precisely the failure participants report, and hiding it turns a diagnosable problem into a support queue.
- Revisit if: the handshake window proves too tight for real client sleep/wake behaviour.

## D-006: Environment pods are ordinary sessions with a `nexus-role` label
- Date: 2026-11-23
- Chose: the browser AttackBox becomes a normal nexus session whose pod carries `nexus-role=env`; pods keep `app=nexus-challenge` so the existing selectors, TTL and cleanup keep working.
- Over: a separate namespace, a separate resource type, or a second orchestrator.
- Because: everything downstream (quota, NetworkPolicy, telemetry, TTL, terminal) already selects on `app=nexus-challenge`. One extra label distinguishes "something you attack" from "somewhere you work" without forking the session model.
- Revisit if: env pods need a different quota or lifecycle than challenge pods, at which point a namespace is cleaner than a label.

## D-007: Artefact volumes are read-only hostPaths
- Date: 2026-11-23
- Chose: `SpawnRequest.Volumes` mounts host directories into every pod container, read-only by default (`ReadWrite` is opt-in, so the zero value is safe), with absolute-path validation and `HostPathDirectory` so a missing directory fails the pod instead of silently creating one.
- Over: a PVC, an initContainer that copies from the web app, or a sidecar downloader.
- Because: one k3s node, one copy on disk, no network dependency at spawn, and a 500 MB forensic image does not get copied 200 times. A PVC needs a storage class for no benefit on a single node.
- Revisit if: nexus goes multi-node, where hostPath stops being meaningful and this becomes object storage or a node-local PV.

## D-008: Environment pods get their own endpoint, not a synthetic challenge
- Date: 2026-11-23
- Chose: `POST /api/v1/sessions/env` spawns an AttackBox with no challenge record.
- Over: creating a hidden `env` challenge row and reusing `POST /api/v1/sessions`.
- Because: the challenge store feeds the challenge list, the leaderboard and telemetry attribution. A fake row leaks into all three and has to be filtered everywhere forever. The endpoint reuses the same pod, session record, TTL, grant and telemetry path, so only the lookup is skipped.
- Revisit if: env pods need per-college variation, where a real resource type is cleaner than a second endpoint.

## D-009: Artefact mounts are named by ID and resolved inside the engine
- Date: 2026-11-23
- Chose: the request carries `artifact_challenge_id`; the engine joins it to `NEXUS_ARTIFACT_ROOT` (default `/var/lib/nexus/artifacts`), rejects anything that is not a plain identifier, and fails with 400 if the directory does not exist.
- Over: accepting a host path from the caller, and over auto-creating the directory.
- Because: a host path from the web app means a compromised or buggy caller can mount `/etc`, `/root` or a docker socket into a participant's pod. Accepting an ID keeps the trust boundary in the engine. Requiring the directory to exist turns a typo into a clear 400 instead of a pod stuck in `ContainerCreating` because hostPath type `Directory` refuses to create it.
- Revisit if: the web app needs to mount several directories per session, where a list of IDs (not paths) is the natural extension.

## D-010: Env pods get internet, challenge pods do not, by default
- Date: 2026-11-23
- Chose: a second NetworkPolicy in `deploy/network-policy-prod.yaml` selecting `nexus-role=env` with permissive egress, while the main prod policy is default-deny for everything.
- Over: giving every pod internet and discovering the attacker does not need it.
- Because: the AttackBox is a browser running arbitrary user commands and it must have internet to be useful — admin, piping tools, package installs, whatever is normal work. A challenge, by contrast, runs the code an attacker is invited to run, so internet access is the privilege the person who wrote the challenge has to ask for, not something to default to. NetworkPolicies are additive, so the env policy only widens the env pods.
- Revisit if: user feedback says people cannot do their work with a browser, at which point reconsider default-deny.

## D-022: Web-app mode relays the terminal through a second engine
- Date: 2026-11-23
- Chose: the engine, when `NEXUS_WS_PROXY_ADDR` is set, proxies `/api/v1/sessions/{id}/terminal` to another engine's terminal endpoint and injects that engine's API key itself.
- Over: a kubelet `pods/exec` or SPDY proxy (that's what `ExecStream` needs, and it bypasses the whole "who is the caller" question), or shipping the key to the browser.
- Because: a real PTY through `kubectl exec` needs the kube-apiserver creds on the connecting pod, and exec has no caller scoping beyond the user's own pod anyway — so by the time a second engine has the same API key, the marginal win is the engine-to-engine link being controllable. The relay still gives a browser something to *see* (errors, echo, compile output) and a place to put the auth check and the ownership check, which the raw stream had neither.
- Revisit if: someone builds the kubelet exec backend — it's better because it works without a second engine.
- Not the answer to the connect test: no need for `VITE_NEXUS_URL` or any node-agent change.

## D-023: Sessions carry their role
- Date: 2026-11-23
- Chose: `state.Session` has a `role` field ("challenge"|"env"), written by both creators and returned by `List`/`Get`.
- Over: deriving role from the pod label via the node agent on every read, and keeping a side channel that cannot go stale.
- Because: the web app (D-022) needs to know whether a session is a BrowserAttackBox before deciding anything about it, including during a control plane restart where the pod label is the only other place the role lives.
- Revisit if: someone proves the label lookup is cheap enough for their scale; then they can drop the field.

## D-024: Env pods get a keep-alive
- Date: 2026-11-23
- Chose: `SpawnRequest.KeepAlive` adds `Command: ["sleep", "infinity"]` to the pod's single container; set for env pods only.
- Over: making challenge pods persist, or relying on images to stay alive.
- Because: an env pod's purpose is to hold a terminal open. Images do not, in general (`alpine:3.19` exits, phase becomes Succeeded, and kubelet's exec refuses: "cannot exec into a container in a completed pod"). The fix is in `k8s/client.go` + `api/sessions.go`.
- Revisit if: someone wants env pods to be image-command-driven, e.g. a custom AttackBox image that starts sshd itself.

## D-025: Capacity guards and VPN IP lifecycle fixes
- Date: 2026-11-27
- Chose:
  1. `deploy/resource-quota.yaml` (`LimitRange` 500m/512Mi default, 2/2Gi max + `ResourceQuota` 250 pods) and `NEXUS_MAX_SESSIONS` global active session cap in `nexus-engine`.
  2. `Store.ReleaseVPNIP` in `redis.go` + `vpn.go` fixes: `VpnStatus.connected` uses `peer.Connected` (180s handshake window), cached `Config` hits re-ensure the WireGuard peer, failed provisioning releases newly claimed IPs, and `Regenerate` pins the user's existing VPN IP.
- Over: leaving `vpn_ips` to leak on node-agent errors or changing a user's VPN IP on key rotation (which strands active `EnsureUserIsolation` iptables rules).
- Because: 200+ concurrent users on a single k3s host cannot survive unbounded pods or leaked `/22` addresses, and "connected" must reflect an actual WireGuard handshake rather than peer presence.
- Revisit if: multi-node k8s replaces single-host limits, or `Regenerate` is explicitly intended to rotate IPs alongside revoking isolation rules.

## D-026: Per-challenge internet_allowed egress opt-in
- Date: 2026-11-27
- Chose: `Challenge.InternetAllowed` (`internet_allowed` boolean, default false) propagated via `SpawnRequest.InternetAllowed` to pod label `nexus-internet=true`, paired with `nexus-challenge-internet` NetworkPolicy in `deploy/network-policy-prod.yaml`.
- Over: keeping all challenge pods strictly offline even when a challenge legitimately needs outbound HTTP/API access.
- Because: NetworkPolicies are additive; default-deny (`nexus-prod-isolate`) stays enforced for all challenge pods unless explicitly opted in at challenge registration.
- Revisit if: per-challenge domain allowlists are needed instead of all-or-nothing egress.

## D-027: Idempotent WireGuard reconciliation and atomic peer rotation
- Date: 2026-12-01
- Chose:
  1. `Store.ListVPNConfigs` (`redis.go`) + `controller.StartVPNReconciler` (`vpn_reconcile.go`) running on startup and every 60s to converge live `wg0` + `wg0.conf` with Redis `vpn:*` (restoring missing/drifted peers and pruning orphaned pubkeys via existing frozen gRPC calls).
  2. Section-aware `filter_peer_block` in `wireguard.rs`, `0600` mode on `wg0.conf.tmp`, and runtime removal of rotated/IP-conflicting pubkeys inside `ensure_peer`.
  3. Mutex-cached `getServerPubKey` (caches only on success) and `MTU = 1380` in `vpn.go`.
- Over: lazy per-request peer repair only, hardcoded 4-line `wg0.conf` stripping, and `sync.Once` error caching.
- Because: `wg0` restarts, key rotations (`Regenerate`), and partial failures otherwise leave zombie `(none)` peers, drop peers until users re-download `.conf`, or wedge server pubkey lookup until engine restart.
- Revisit if: WireGuard peer count grows large enough to require incremental diffing or a dedicated `SyncWireGuardPeers` RPC.

## D-028: Provisioning parity across setup.sh and nexus-installer
- Date: 2026-12-01
- Chose: update both `deploy/setup.sh` and `nexus-installer/internal/installer.go` to create `/var/lib/nexus/artifacts`, set `NEXUS_ENV_IMAGE=nexus-kali-slim:latest`, `NEXUS_ARTIFACT_ROOT=/var/lib/nexus/artifacts`, and `NEXUS_MAX_SESSIONS=250`, apply `LimitRange`/`ResourceQuota` (`250` pods), and apply the 3-policy prod NetworkPolicy set (default-deny egress + `nexus-env-internet` + `nexus-challenge-internet`); also ensure `/var/lib/nexus/redis` is created and detect the default outbound interface for `wg0` MASQUERADE in `nexus-installer`.
- Over: updating only `deploy/setup.sh` or relying on manual systemd drop-ins after install.
- Because: `nexus-installer` is the primary binary provisioning path while `deploy/setup.sh` remains the shell fallback; fresh installs must match the hardened runtime configuration out of the box.
- Revisit if: `deploy/setup.sh` is formally retired in favor of `nexus-installer` alone.

## D-029: Buffered event telemetry, session_type labels, and 30d Prometheus/node_exporter stack
- Date: 2026-12-01
- Chose:
  1. Ported `feat/telemetry-t1-scrape-stack` (`deploy/monitoring/**`, `kubectl-proxy`, `kube-state-metrics` with `runAsNonRoot`, provisioned Grafana dashboard) onto `main` with `30d` / `2GB` Prometheus retention and `prom/node-exporter:v1.8.2`.
  2. Replaced per-write `fsync` in `telemetry/events.go` with a buffered channel flushing every `1s` or `50` events (`Close()` on shutdown).
  3. Added `session_type="env"|"challenge"` labels to `nexus_session_create_*` and `nexus_active_sessions` metrics + `events.jsonl`, added `terminal_connected`/`terminal_disconnected` events (`duration_ms`, `rx_bytes`, `tx_bytes`), and added `nexus_vpn_active_handshakes` gauge + one-time `vpn_handshake_seen` event in `vpn_reconcile.go`.
- Over: per-write `fsync` on `events.jsonl`, 15d Prometheus retention, and building an in-app BI reporting UI before Dec 18-19.
- Because: avoids disk I/O contention under 200-user load, preserves event TSDB blocks for 30 days for offline DuckDB/Python post-event reporting, and separates AttackBox vs. Challenge vs. active VPN adoption cleanly.
- Revisit if: post-event reporting moves to a live warehouse or `events.jsonl` volume requires rotation.
## D-030: AttackBox isolation - no API token, least privilege, internet-only egress
- Date: 2026-12-13
- Chose: (1) pods never mount a service account token (`automountServiceAccountToken: false`) and get no Service env vars (`enableServiceLinks: false`); (2) every container runs with seccomp `RuntimeDefault`, `allowPrivilegeEscalation: false` and `capabilities.drop: [ALL]`, re-adding only `NET_RAW` for the AttackBox (nmap SYN/UDP scans) and `NET_RAW` + `NET_BIND_SERVICE` for challenge containers; (3) the `nexus-env-internet` NetworkPolicy allows DNS and `0.0.0.0/0` with `except: [10.42.0.0/16, 10.43.0.0/16, 10.8.0.0/22, 169.254.0.0/16]`.
- Over: leaving the default SA token mounted and `egress: - {}` for env pods, or forcing participants into a non-root user.
- Because: root inside an ephemeral pod is expected for a CTF AttackBox, but root in the container must not become reach to the k3s API, Redis, the engine, other participants' pods or the node. The token would let a compromised box query the API; the open egress let it reach the control plane on the pod network; the WireGuard pool exclusion keeps one participant off another's VPN address even if the node-agent ipset rules fail.
- Trade-off: the node's own LAN IP is not excluded (it is unknown per deployment), so the engine's :8081 stays reachable from a pod unless the deployment adds its subnet to the `except` list; apt and public tooling still work.
- Revisit if: the event runs with a custom pod/service CIDR, or the engine moves off the node network.

## D-031: Per-user NetworkPolicy ties a participant's pods together
- Date: 2026-12-13
- Chose: the engine creates one `nexus-user-<id>` NetworkPolicy per participant (ingress and egress to pods with the same `app=nexus-challenge, nexus-user-id=<id>` labels) when a pod spawns, and deletes it when that user has no pods left.
- Over: relying on the static `nexus-prod-isolate` policy alone, which allows egress to every challenge pod and cannot express "same user as me".
- Because: an AttackBox must reach the challenge pods spawned by the same participant (e.g. the webshell pings the challenge pod directly on the pod network) but must not reach another participant's pods. NetworkPolicy selectors are static, so the only way to express identity-scoped reachability is a policy generated per identity.
- Trade-off: one extra Kubernetes object per active participant, and the engine needs NetworkPolicy RBAC (it runs with the k3s admin kubeconfig today). Sessions without a user id fall back to the static policies only.
- Revisit if: the engine moves off cluster-admin, in which case its role must include networkpolicies in nexus-challenges.

## D-032: The stack lives on nexus-vm for testing; passwordless sudo there is deliberate
- Date: 2026-12-13
- Facts: the whole Nexus stack (k3s, nexus-engine, nexus-node-agent, Redis, the local registry) currently runs on one VM: `ssh nexus-vm` (hostname `nexus-server`, 192.168.122.125). Passwordless sudo is enabled on that host so agents and operators can manage k3s, systemd units and images without prompts.
- Chose: keep passwordless sudo and the single-VM layout for testing, and record it here so future agents know where the deployment is instead of enumerating the network, and do not "harden" it away.
- Over: locking sudo down now and splitting services across hosts; that is the event deployment.
- Because: the 4 x 32 GB college nodes are not in use yet. Once they are, the stack moves there and this becomes a dev/staging box; the event host should not rely on passwordless sudo from an agent account.
- Revisit if: the stack is migrated to the 4-node cluster (update this entry with the new addresses), or the VM becomes participant-reachable.

## D-033: On one node, egress policies are the isolation gate, not ingress
- Date: 2026-12-13
- Finding: kube-router evaluates the source pod's egress chain and the destination pod's ingress chain in the same forwarding pass. A `MARK accept` set by any source-side egress rule survives into the destination's chain, whose final `REJECT` only fires when the mark is unset. So a broad egress allow (the old same-selector rule in `nexus-prod-isolate`) effectively disabled cross-pod ingress isolation on the single-node test VM. Verified with iptables counters: the REJECT rule stayed at 0 packets while the policy accept mark was set.
- Chose: remove the broad same-selector egress rule from `nexus-prod-isolate`, keep only DNS there, and rely on the per-user policy (D-031) plus internet-except-cluster egress for legitimate traffic. Re-verified on the VM: same-user pod reachable, cross-user refused (REJECT), internet still 200.
- Because: egress is evaluated on the sender, so restricting it cannot be bypassed by a mark leak from elsewhere; it also keeps a compromised box from sending anything to another participant's pod in the first place.
- Trade-off: pack sidecars that need pod-to-pod (not localhost) traffic depend on the per-user policy existing, i.e. on a non-empty user id.
- Revisit if: the cluster becomes multi-node (kube-router then evaluates each side on its own node) or moves to a CNI with per-pod policy namespaces.

## D-034: Strip nmap's file capabilities in the AttackBox image

- Decision: `deploy/kali-slim/Dockerfile` runs `setcap -r /usr/lib/nmap/nmap` after installing the tools.
- Why: Kali ships nmap with file capabilities (`cap_net_bind_service,cap_net_admin,cap_net_raw=eip`). The pod drops ALL and keeps only NET_RAW, and Linux refuses to execve a file whose file capabilities are not all in the bounding set - `nmap` failed with "Operation not permitted" even though raw sockets worked. The shell already runs as root with NET_RAW, so the file capabilities add nothing.
- Alternatives rejected: adding NET_ADMIN/NET_BIND_SERVICE to env pods (widens privileges for no functional gain).
- Note: other tools (binwalk, exiftool, ...) are unaffected - they carry no file capabilities - but they must be installed in the image to exist at all.


## D-035: The installer is hardened to match setup.sh and fail loudly

- Date: 2026-12-14
- Finding: an installer run on the VM left real gaps behind: k3s installed without sudo and with no wait for the API or node Ready; the containerd socket perms reverted on every k3s restart; the local registry had no data volume and no `/etc/rancher/k3s/registries.yaml`, so containerd would try HTTPS against a plain-HTTP registry; Redis bound to all interfaces; mTLS certs were regenerated on every run, the server cert had no `IP:127.0.0.1` SAN (the engine dials localhost) and the client cert had no clientAuth EKU; the node agent lacked `CAP_NET_RAW`; the prod network policy allowed env pods all egress (regressing D-030/D-033); `engine.env` was rewritten with a rotated API key on every re-install run as a non-root user; the install log was world-readable and contained registry passwords.
- Chose: fix each of these in the installer, including idempotent mTLS that keeps an existing CA, a loopback-only Redis with a PING wait, a running-only registry check with a data volume, and preserving `engine.env` keys the installer does not manage (e.g. `NEXUS_WG_ENDPOINT`).
- Because: the installer is what runs on the actual event nodes, and every one of these failures is silent or only shows up hours later; the TUI hides it until the end.
- Trade-off: the installer still has no unit tests (it is mostly shell orchestration); the gate is `go build ./...`, `go vet ./...` and a re-run on the VM.
- Revisit if: setup.sh and the installer drift again - they must stay at parity, or one of the two should be deleted.

## D-036: AttackBox egress excludes every private range, and grants survive until revoked

- Date: 2026-12-14
- Finding: the isolation matrix on `nexus-vm` showed an AttackBox reaching the k3s API at `10.43.0.1:443` even though `nexus-env-internet` excluded `10.43.0.0/16`. A Service IP is DNAT-ed by kube-proxy to the node's real address (`192.168.122.125:6443`), and egress policy is evaluated after that, so excluding only the k3s subnets left the node reachable.
- Also found: an ipset entry for a dead pod survived a terminate while the node agent was down; a reused pod IP would then be reachable from the previous user's box.
- Chose: exclude `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16` and `169.254.0.0/16` in the env-pod egress rule (public internet only), and keep a grant record until `RevokePodAccess` succeeds. The controller retries/prunes grants whose session record or pod is gone, at startup and every 5 minutes.
- Over: excluding only the k3s subnets, and deleting the grant unconditionally.
- Because: policies must be written against the post-DNAT destination, and retrying is the only way to heal an ipset entry once the agent was unreachable at revoke time.
- Verified on `nexus-vm`: `10.43.0.1:443` and `192.168.122.125:6443` are now BLOCKED from an AttackBox while `example.com` still returns 200; a grant left by an agent-down terminate was pruned on engine restart and its ipset entry disappeared.
- Trade-off: a grant record can persist while the agent is down (intended retry state). The frozen nodeagent proto has no ipset-listing RPC, so an entry with no grant record cannot be reconciled by the engine.
- Revisit if: the nodeagent proto gains a listing/prune RPC.

## D-037: The engine generates and persists an API key instead of running open

- Date: 2026-12-14
- Finding: on `nexus-vm` `NEXUS_API_KEY` was empty in both `engine.env` and the rlabz `.env`, so `RequireAPIKey` disabled auth and `/api/v1/admin/*` answered 200 without any header - on a port bound to `0.0.0.0:8081`. Anyone on the LAN could spawn or kill sessions and read VPN private keys from `/vpn/config`.
- Chose: `config.EnsureAPIKey()` runs at engine startup. A missing key is generated (32 random bytes, hex) and written back to `ConfigPath` (`/etc/nexus/engine.env`), preserving every other line in the file. In prod mode, failing to persist the key is fatal; in dev it warns and keeps auth disabled.
- Over: leaving it to the installer and setup.sh (both already generate one, and the VM still ended up with an empty value), and over failing closed on a missing key (an install with no writable config would be unbootable).
- Because: the safe state has to be the default at the process that serves the API, not a convention two scripts have to remember.
- Trade-off: the engine writes to its own config file at startup (a side effect in a component that used to be read-only); a key rotation requires restarting the engine and every client (rlabz backend, Prometheus api-key file, CLI config).
- Verified on `nexus-vm`: key generated and persisted (64 chars, one line), no auth 401, wrong key 401, real key 200; rlabz backend and Prometheus updated with the same key (backend 200 with it, 401 without; all scrape targets up).
- Revisit if: keys move to a proper secret store or per-client tokens.
## D-038: setup.sh works when only deploy/ is shipped to a node

- Date: 2026-12-17
- Finding: deploying to the 4-node k3s cluster from a copied `deploy/` directory (no source checkout beside it) crashed three ways: `REPO_ROOT` was read by the build phase before Phase 7 defined it (`unbound variable` under `set -u`); apt has no `rust` package on Ubuntu (`E: Unable to locate package rust`, the package is `rustc`); and the build phase unconditionally ran go/cargo builds in source dirs that do not exist on the node.
- Chose: hoist `SCRIPT_DIR`/`REPO_ROOT` to the top of setup.sh, map `rust` to `rustc` for apt in `resolve_pkg`, and gate each build on its source dir existing so it falls through to the already-in-PATH install path.
- Because: setup.sh is the provisioning path for every install and must work when only `deploy/` is shipped to the node; binaries already installed by the installer take priority over rebuilding.
- Trade-off: standalone runs no longer rebuild binaries from source (intended); runs from a full checkout behave as before.
- Revisit if: deploy/ and the repo layout diverge further, or the installer fully replaces setup.sh.

## D-039: setup.sh installs the CNI plugins after nerdctl

- Date: 2026-12-19
- Finding: nerdctl's default bridge network needs the full containernetworking plugin set in /opt/cni/bin; k3s ships only bridge/firewall/host-local/loopback/portmap (no tuning), so the first `nerdctl run` died with `needs CNI plugin "bridge" (then "tuning")`.
- Chose: install the pinned containernetworking plugins (v1.10.0) into /opt/cni/bin right after the nerdctl phase when bridge or tuning is missing, mirroring what the installer now does.
- Because: setup.sh is a provisioning path and must leave the host able to run containers, not just k3s.
- Trade-off: one extra ~30 MB download from GitHub at install time.
- Revisit if: nerdctl starts shipping a CNI setup step of its own.

## D-040: Peak concurrency is a recording rule over the active-sessions gauge

- Date: 2026-12-19
- Finding: rules.yaml had spawn latency, VPN pool and repair rules but nothing for peak concurrency, which the event report needs.
- Chose: `nexus:peak_concurrency:max = max_over_time(nexus_active_sessions[1h])`, added next to the existing nexus_recording group.
- Because: the gauge already exists in the engine metrics; no new scrape target is needed.
- Trade-off: it is the max over a rolling hour, so the event-wide peak is the max of this series over the event window (the export script does that).
- Revisit if: per-session series arrive (T2) and an exact concurrent count can be computed instead.
