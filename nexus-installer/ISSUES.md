# Installer issues log

Bugs and gaps hit while deploying the stack on the 4-node k3s cluster
(2026-12-17). Two install paths are covered: the TUI installer
(nexus-installer/) and the script deploy/setup.sh.

## nexus-installer

1. **TTY-only, no non-interactive mode.** FIXED 2026-12-18: `nexus-installer --non-interactive` runs every phase without the TUI; `--mode/--redis/--registry/--registry-url/--registry-user/--registry-pass/--engine-port/--agent-port` set the choices (defaults match the TUI). Verified: builds, flag parsing and validation; a full run still needs a node.
   Was:
   Running the binary without a terminal fails immediately:
   `could not open a new TTY: open /dev/tty: no such device or address`.
   Needs a `--non-interactive` / headless mode for cluster nodes managed over SSH.

2. **Prebuilt binary download from GitLab always falls back to local build.** PARTIAL 2026-12-18: `NEXUS_BINARY_BASE_URL` overrides the package URL (mirror or private GitLab). Root cause of the default 404 still unconfirmed (likely a private project or a missing package for the tag).
   Version v0.1.2-beta. The generic-package download (nexus-framework and
   legacy nexus-oss fallback) fails, so the installer always ends up compiling
   from source. Investigate: package missing for this tag, or project not public?

3. **Repo-root detection is fragile.** FIXED 2026-12-18: detectRepoRoot() honours NEXUS_REPO_ROOT, walks up 4 levels, and the local build fails with a clear message when no checkout is found.
   Was:
   It walks up max 3 levels from cwd looking for `nexus-engine/`. Run from
   `$HOME` it lands on `/` and dies with `cd: can't cd to /nexus-engine`.
   Should accept `NEXUS_REPO_ROOT` env var and/or print a clear error telling
   the user to run it from the repo checkout.

4. **No CNI plugin setup for nerdctl.** FIXED 2026-12-18: InstallNerdctl now installs the containernetworking plugins into /opt/cni/bin, extracts buildkitd/buildctl when missing, and enables a buildkitd unit on /run/buildkit/buildkitd.sock.
   Was:
   On a host where /opt/cni/bin lacks the full containernetworking/plugins set,
   the registry container creation dies with:
   `needs CNI plugin "bridge" (then "tuning") to be installed in CNI_PATH`.
   k3s ships only bridge/firewall/host-local/loopback/portmap (no tuning).
   The installer should verify/install the plugins before the first nerdctl run.

5. **Rerun idempotency unverified.** (Still open - needs a rerun on a node. Improved 2026-12-18: a stopped nexus-redis is started instead of skipped, and unit-file write errors are surfaced instead of moving stale files.)
   A failed run leaves nexus-registry and nexus-redis containers running;
   rerunning the installer with existing containers needs a test (does it
   recreate cleanly or fail on name conflict?).

6. **Aborts at Phase 11: `mkdir /etc/nexus/monitoring: permission denied`.**
   SetupMonitoring created root-owned dirs under /etc/nexus with os.MkdirAll
   as the installing user (and the --non-interactive engine.env error seen
   earlier was a stale checked-in binary, see #11). FIXED 2026-12-17: dirs are
   created with `sudo mkdir -p` and chowned to the installing user before the
   files are written.

11. **Stale local nexus-installer binary.** (The binary is gitignored, not checked in - a stale local build was what ran.)
   nexus-installer/nexus-installer predates current source (it still wrote
   /etc/nexus/engine.env directly as the user). Always rebuild from source
   before deploying: `cd nexus-installer && go build -o nexus-installer .`

12. **Cosmetic: `sudo: 'restorecon': command not found`** on non-SELinux - FIXED 2026-12-18: guarded with `command -v restorecon` in SetupServices.
   distros (Ubuntu). Guard with `command -v restorecon`.

7. **Node agent `sudo mv` fails on hardlinked destination.** FIXED 2026-12-18: every binary install uses `sudo install -m755` instead of `mv` (both the downloaded and the locally built paths).
   `mv: 'target/release/nexus-node-agent' and '/usr/local/bin/nexus-node-agent'
   are the same file` - when the installed binary shares an inode with the
   cargo build output (link count 2), `mv` refuses. Use
   `sudo install -m755 target/release/nexus-node-agent /usr/local/bin/`
   (same for the Go binaries) instead of `mv`.

13. **CLI ignores `NEXUS_API_KEY` env var when config.json exists.** FIXED 2026-12-18: LoadConfig applies NEXUS_API_KEY as an override to the file value.
   nexus-cli only reads env vars when the config file is missing
   (config.go LoadConfig), so exporting NEXUS_API_KEY has no effect on a
   provisioned host - everything 401s until api_key is inside
   ~/.config/nexus/config.json. Either honour the env var as an override or
   print a hint on 401 pointing at the config file.

14. **CLI: challenge/session commands built with an unconfigured client.**
    root.go called `newChallengeCmd(makeClient())` / `newSessionCmd(makeClient())`
    at construction time, before PersistentPreRunE loads the config - so those
    commands sent no Authorization header and every call 401'd, even with a
    correct api_key in config.json (admin commands used the factory and worked).
    FIXED 2026-12-17: Client.Configure() re-points a shared client after the
    config loads.

15. **Challenge build context path.** FIXED 2026-12-18 in nexus-cli: `challenge register` stages the build context into /tmp/nexus-build-<name> when the Dockerfile/compose lives outside the engine's allowed build paths (/opt/nexus/challenges, /tmp).

16. **`challenge register` fails: nerdctl build needs BuildKit.**
    `buildctl` is not installed and `buildkitd` isn't running, so
    `nerdctl build` dies with "no buildkit host is available". The installer
    installs nerdctl but never BuildKit. Fix: ship buildkitd/buildctl and a
    buildkitd systemd unit (socket /run/buildkit/buildkitd.sock) as part of
    the stack install.

17. **Artifacts break on multi-node: hostPath + no shared storage.**
    The engine mounts /var/lib/nexus/artifacts/<id> as a hostPath into env
    pods, but the installer sets up no shared storage. A pod scheduled on a
    worker without the dir stays ContainerCreating:
    `MountVolume.SetUp failed ... hostPath type check failed ... does not exist`.
    Needs an NFS export of the artifact root from node1 mounted at the same
    path on every node (playbook: nexus-private/setup-nodes/ansible/nfs-artifacts.yml).

## deploy/setup.sh

7. **REPO_ROOT used before definition.**
   Line ~275 (build phase) used `$REPO_ROOT` but it was only set at line ~585
   (Phase 7), crashing with `REPO_ROOT: unbound variable` under `set -u`.
   FIXED 2026-12-17 (hoisted SCRIPT_DIR/REPO_ROOT to the top of the script).

8. **Build phase assumes a full source checkout.**
   When only deploy/ is copied to the node, it tries `go build` in a
   nonexistent dir. Now guarded with `[[ -d ... ]]` so it falls through to
   "already in PATH". Consider making this the documented deployment model.

9. **apt has no `rust` package.**
   `pkg_install rust cargo` dies on Ubuntu (`E: Unable to locate package rust`);
   the package is `rustc`. FIXED 2026-12-17 (resolve_pkg maps rust -> rustc for apt).

10. **Same CNI gap as #4.** FIXED 2026-12-18: deploy/setup.sh installs the containernetworking plugins into /opt/cni/bin after the nerdctl phase.

## Environment notes (not bugs)

- The 4-node cluster is headless (multi-user.target, gdm disabled); node3's
  black screen was the NVIDIA AD107GL + nouveau gsp error, sidestepped by headless boot.
