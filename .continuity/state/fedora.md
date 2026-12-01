# Auto state (machine-written; do not edit)
- host: fedora
- time: 2026-12-01T09:04:38Z
- branch: feat/admin-atomic-ops
- head: 767280a Merge branch 'feat/telemetry-monitoring-stack' into 'main'
## Changed files (staged or unstaged)
M  nexus-engine/internal/api/admin.go
M  nexus-engine/internal/api/routes.go
M  nexus-engine/internal/api/sessions.go
M  nexus-engine/internal/config/config.go
M  nexus-engine/internal/k8s/client.go
?? analysis.zip
?? docs/nexus-telemetry-plan.md
?? docs/nexus-telemetry-plan.tex
## Recent commits
767280a Merge branch 'feat/telemetry-monitoring-stack' into 'main'
41d0891 feat(telemetry): buffered events, session_type labels, and 30d Prometheus/node_exporter stack
d7a5d01 Merge branch 'feat/setup-installer-hardening' into 'main'
b6cd284 chore(deploy): harden setup.sh and nexus-installer for AttackBox, quotas, and egress policies
0469c36 Merge branch 'feat/wireguard-idempotent-reconcile' into 'main'
47962ac feat(vpn): return last_handshake_unix and handshake_age_seconds in status
f529490 Merge branch 'feat/wireguard-idempotent-reconcile' into 'main'
0238c4f fix(vpn): idempotent WireGuard reconciliation and anti-drift hardening
