# Auto state (machine-written; do not edit)
- host: fedora
- time: 2026-12-01T07:08:54Z
- branch: feat/setup-installer-hardening
- head: 0469c36 Merge branch 'feat/wireguard-idempotent-reconcile' into 'main'
## Changed files (staged or unstaged)
M  .continuity/DECISIONS.md
M  deploy/setup.sh
M  nexus-installer/internal/installer.go
?? analysis.zip
?? docs/nexus-telemetry-plan.md
?? docs/nexus-telemetry-plan.tex
## Recent commits
0469c36 Merge branch 'feat/wireguard-idempotent-reconcile' into 'main'
47962ac feat(vpn): return last_handshake_unix and handshake_age_seconds in status
f529490 Merge branch 'feat/wireguard-idempotent-reconcile' into 'main'
0238c4f fix(vpn): idempotent WireGuard reconciliation and anti-drift hardening
325acc3 Merge branch 'feat/kali-slim-and-egress' into 'main'
e1e7a8f chore(continuity): update PROGRESS.md for MR !9 and kali-slim verification
281b313 docs(continuity): handoff progress and session log
22a9ecc feat(networkpolicy): add per-challenge internet_allowed egress opt-in (D-026)
