# Auto state (machine-written; do not edit)
- host: fedora
- time: 2026-12-01T06:20:48Z
- branch: feat/wireguard-idempotent-reconcile
- head: 325acc3 Merge branch 'feat/kali-slim-and-egress' into 'main'
## Changed files (staged or unstaged)
M  .continuity/DECISIONS.md
M  nexus-engine/cmd/main.go
M  nexus-engine/internal/api/vpn.go
A  nexus-engine/internal/controller/vpn_reconcile.go
A  nexus-engine/internal/controller/vpn_reconcile_test.go
M  nexus-engine/internal/state/redis.go
M  nexus-node-agent/src/adapters/wireguard.rs
?? analysis.zip
?? docs/nexus-telemetry-plan.md
?? docs/nexus-telemetry-plan.tex
## Recent commits
325acc3 Merge branch 'feat/kali-slim-and-egress' into 'main'
e1e7a8f chore(continuity): update PROGRESS.md for MR !9 and kali-slim verification
281b313 docs(continuity): handoff progress and session log
22a9ecc feat(networkpolicy): add per-challenge internet_allowed egress opt-in (D-026)
43ed641 Merge branch 'feat/attackbox-env-session' into 'main'
0344951 feat(engine): add capacity guards, VPN lifecycle fixes, and slim Kali Dockerfile (D-025)
8b57201 docs(continuity): sync PROGRESS.md with HEAD and MR !8
61acc34 docs(continuity): D-024 env pod keep-alive
