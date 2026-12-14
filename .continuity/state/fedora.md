# Auto state (machine-written; do not edit)
- host: fedora
- time: 2026-12-14T17:19:54Z
- branch: main
- head: 85d67ab docs(continuity): set goal - prod-mode readiness on nexus-vm (load test excluded)
## Changed files (staged or unstaged)
M  nexus-installer/internal/exec.go
M  nexus-installer/internal/installer.go
M  nexus-installer/internal/utils.go
M  nexus-installer/main.go
M  nexus-installer/model.go
?? docs/nexus-telemetry-plan.md
?? docs/nexus-telemetry-plan.tex
## Recent commits
85d67ab docs(continuity): set goal - prod-mode readiness on nexus-vm (load test excluded)
c6666d8 docs(continuity): event stack is CTF-only, no Judge0 on the nodes
0bfe1ad chore: ignore analysis.zip locally
702457e docs: document shared git hooks setup
11e6d10 docs(continuity): nmap-capped image rebuilt and rolled out on nexus-vm
bd551d4 docs(continuity): /22 per node is not supported by this k3s version
11fccdb fix(attackbox): strip nmap file capabilities in the slim image
2666543 fix(security): make egress the isolation gate and clean up user policies
