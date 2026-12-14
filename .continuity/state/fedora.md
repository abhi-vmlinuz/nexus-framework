# Auto state (machine-written; do not edit)
- host: fedora
- time: 2026-12-14T17:20:25Z
- branch: main
- head: 54fe48b fix(installer): harden against real-host failures and match setup.sh
## Changed files (staged or unstaged)
M  .continuity/DECISIONS.md
M  .continuity/PROGRESS.md
?? docs/nexus-telemetry-plan.md
?? docs/nexus-telemetry-plan.tex
## Recent commits
54fe48b fix(installer): harden against real-host failures and match setup.sh
85d67ab docs(continuity): set goal - prod-mode readiness on nexus-vm (load test excluded)
c6666d8 docs(continuity): event stack is CTF-only, no Judge0 on the nodes
0bfe1ad chore: ignore analysis.zip locally
702457e docs: document shared git hooks setup
11e6d10 docs(continuity): nmap-capped image rebuilt and rolled out on nexus-vm
bd551d4 docs(continuity): /22 per node is not supported by this k3s version
11fccdb fix(attackbox): strip nmap file capabilities in the slim image
