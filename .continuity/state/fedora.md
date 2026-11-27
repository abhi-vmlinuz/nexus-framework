# Auto state (machine-written; do not edit)
- host: fedora
- time: 2026-11-27T10:46:03Z
- branch: feat/kali-slim-and-egress
- head: 43ed641 Merge branch 'feat/attackbox-env-session' into 'main'
## Changed files (staged or unstaged)
M  .continuity/DECISIONS.md
M  deploy/network-policy-prod.yaml
M  nexus-engine/internal/api/challenges.go
M  nexus-engine/internal/api/sessions.go
M  nexus-engine/internal/k8s/client.go
M  nexus-engine/internal/state/redis.go
?? analysis.zip
?? docs/nexus-telemetry-plan.md
?? docs/nexus-telemetry-plan.tex
## Recent commits
43ed641 Merge branch 'feat/attackbox-env-session' into 'main'
0344951 feat(engine): add capacity guards, VPN lifecycle fixes, and slim Kali Dockerfile (D-025)
8b57201 docs(continuity): sync PROGRESS.md with HEAD and MR !8
61acc34 docs(continuity): D-024 env pod keep-alive
f96b829 fix(engine): env pods keep the container alive
89b0511 feat(engine): session records carry a role
1732e3f docs(continuity): D-022 web-app mode
4cd07b4 feat(engine): web-app mode for the session terminal
