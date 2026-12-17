# Auto state (machine-written; do not edit)
- host: fedora
- time: 2026-12-17T08:43:04Z
- branch: main
- head: 01733c1 fix(installer): create monitoring config dirs with sudo and chown to the installing user
## Changed files (staged or unstaged)
 M .continuity/PROGRESS.md
 M deploy/setup.sh
M  nexus-cli/client/client.go
M  nexus-cli/cmd/root.go
?? docs/nexus-telemetry-plan.md
?? docs/nexus-telemetry-plan.tex
?? nexus-installer/ISSUES.md
## Recent commits
01733c1 fix(installer): create monitoring config dirs with sudo and chown to the installing user
715f4c6 docs(continuity): setup.sh not started yet on node1
8a7147d docs(continuity): 4-node k3s cluster up, static IPs, progress before session compaction
631ef5e docs(bringup): all 4 nodes configured (node4 = 10.99.0.20)
c01bf6f docs(bringup): 3 of 4 nodes configured (10.99.0.143/.66/.91)
a2b429e docs(bringup): per-node tool list for the event nodes
1e2535d docs(bringup): record the 4-node hardware setup and the wired-uplink findings
416b88e docs(continuity): session log - prod readiness, isolation, installer
