# Auto state (machine-written; do not edit)
- host: fedora
- time: 2026-12-14T18:09:08Z
- branch: main
- head: 72d2274 fix(security): AttackBox egress blocks all private ranges; grants retry until revoked
## Changed files (staged or unstaged)
M  nexus-engine/cmd/main.go
M  nexus-engine/internal/api/auth.go
M  nexus-engine/internal/api/challenges.go
M  nexus-engine/internal/api/registry.go
M  nexus-engine/internal/api/vpn.go
M  nexus-engine/internal/config/config.go
A  nexus-engine/internal/config/config_test.go
M  nexus-engine/internal/nodeagent/client.go
M  nexus-engine/internal/registry/builder.go
M  nexus-engine/internal/registry/compose.go
?? docs/nexus-engine-report.md
?? docs/nexus-telemetry-plan.md
?? docs/nexus-telemetry-plan.tex
## Recent commits
72d2274 fix(security): AttackBox egress blocks all private ranges; grants retry until revoked
89228ef docs(continuity): correct the grafana note - provisioning files were already tracked
af18f4a fix(monitoring): restore grafana provisioning files and record the verified stack
247345f docs(continuity): prod-mode e2e passed on nexus-vm, grant-leak fix deployed
787789b fix(engine): delete pod grant records even when the node agent is unavailable
045f605 docs(continuity): record D-035 installer hardening and the prod-mode session state
54fe48b fix(installer): harden against real-host failures and match setup.sh
85d67ab docs(continuity): set goal - prod-mode readiness on nexus-vm (load test excluded)
