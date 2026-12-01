# Auto state (machine-written; do not edit)
- host: fedora
- time: 2026-12-01T08:17:05Z
- branch: feat/telemetry-monitoring-stack
- head: d7a5d01 Merge branch 'feat/setup-installer-hardening' into 'main'
## Changed files (staged or unstaged)
M  .continuity/DECISIONS.md
D  deploy/monitoring/dashboard.json
M  deploy/monitoring/grafana-dashboard.json
A  deploy/monitoring/grafana/provisioning/dashboards/nexus.yml
A  deploy/monitoring/grafana/provisioning/datasources/prometheus.yml
A  deploy/monitoring/kube-state-metrics.yaml
A  deploy/monitoring/prometheus.yml
A  deploy/monitoring/rules.yaml
M  deploy/setup.sh
M  docs/quickstart.md
M  docs/runbook.md
M  nexus-engine/cmd/main.go
M  nexus-engine/internal/api/metrics.go
M  nexus-engine/internal/api/sessions.go
M  nexus-engine/internal/api/terminal.go
M  nexus-engine/internal/controller/vpn_reconcile.go
M  nexus-engine/internal/telemetry/events.go
A  nexus-engine/internal/telemetry/events_test.go
M  nexus-installer/internal/installer.go
M  nexus-installer/main.go
?? analysis.zip
?? docs/nexus-telemetry-plan.md
?? docs/nexus-telemetry-plan.tex
## Recent commits
d7a5d01 Merge branch 'feat/setup-installer-hardening' into 'main'
b6cd284 chore(deploy): harden setup.sh and nexus-installer for AttackBox, quotas, and egress policies
0469c36 Merge branch 'feat/wireguard-idempotent-reconcile' into 'main'
47962ac feat(vpn): return last_handshake_unix and handshake_age_seconds in status
f529490 Merge branch 'feat/wireguard-idempotent-reconcile' into 'main'
0238c4f fix(vpn): idempotent WireGuard reconciliation and anti-drift hardening
325acc3 Merge branch 'feat/kali-slim-and-egress' into 'main'
e1e7a8f chore(continuity): update PROGRESS.md for MR !9 and kali-slim verification
