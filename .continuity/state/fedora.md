# Auto state (machine-written; do not edit)
- host: fedora
- time: 2026-12-14T18:09:08Z
- branch: main
- head: 626bc2e feat(engine): generate and persist an API key when none is configured
## Changed files (staged or unstaged)
M  .continuity/DECISIONS.md
M  .continuity/PROGRESS.md
A  docs/nexus-engine-report.md
?? docs/nexus-telemetry-plan.md
?? docs/nexus-telemetry-plan.tex
## Recent commits
626bc2e feat(engine): generate and persist an API key when none is configured
72d2274 fix(security): AttackBox egress blocks all private ranges; grants retry until revoked
89228ef docs(continuity): correct the grafana note - provisioning files were already tracked
af18f4a fix(monitoring): restore grafana provisioning files and record the verified stack
247345f docs(continuity): prod-mode e2e passed on nexus-vm, grant-leak fix deployed
787789b fix(engine): delete pod grant records even when the node agent is unavailable
045f605 docs(continuity): record D-035 installer hardening and the prod-mode session state
54fe48b fix(installer): harden against real-host failures and match setup.sh
