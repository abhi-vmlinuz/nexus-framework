# Auto state (machine-written; do not edit)
- host: fedora
- time: 2026-12-02T17:35:38Z
- branch: feat/admin-capacity-apis
- head: 6824ed5 Merge branch 'feat/admin-atomic-ops' into 'main'
## Changed files (staged or unstaged)
M  nexus-engine/internal/api/admin.go
M  nexus-engine/internal/api/cluster.go
A  nexus-engine/internal/api/cluster_quotas_test.go
M  nexus-engine/internal/api/routes.go
M  nexus-engine/internal/config/config.go
?? analysis.zip
?? docs/nexus-telemetry-plan.md
?? docs/nexus-telemetry-plan.tex
## Recent commits
6824ed5 Merge branch 'feat/admin-atomic-ops' into 'main'
2010475 feat(admin): add atomic session/pod/VPN admin ops and spawns_paused config
767280a Merge branch 'feat/telemetry-monitoring-stack' into 'main'
41d0891 feat(telemetry): buffered events, session_type labels, and 30d Prometheus/node_exporter stack
d7a5d01 Merge branch 'feat/setup-installer-hardening' into 'main'
b6cd284 chore(deploy): harden setup.sh and nexus-installer for AttackBox, quotas, and egress policies
0469c36 Merge branch 'feat/wireguard-idempotent-reconcile' into 'main'
47962ac feat(vpn): return last_handshake_unix and handshake_age_seconds in status
