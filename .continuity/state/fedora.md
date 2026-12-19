# Auto state (machine-written; do not edit)
- host: fedora
- time: 2026-12-19T07:46:16Z
- branch: event-prep-fixes
- head: cc2c713 fix: hardlink-safe binary installs, API key env override, CNI in setup.sh
## Changed files (staged or unstaged)
M  .continuity/DECISIONS.md
M  .continuity/PROGRESS.md
M  deploy/monitoring/rules.yaml
M  nexus-engine/cmd/main.go
M  nexus-engine/internal/api/testhelpers_test.go
M  nexus-engine/internal/controller/controller.go
M  nexus-engine/internal/k8s/client.go
?? docs/nexus-telemetry-plan.md
?? docs/nexus-telemetry-plan.tex
## Recent commits
cc2c713 fix: hardlink-safe binary installs, API key env override, CNI in setup.sh
b166bb2 docs(continuity): retest checklist for the patch round
e9ee8d9 feat: headless installer mode, build-context staging, binary URL override
93e7202 fix(installer): prepare CNI plugins and BuildKit, harden repo-root detection
cae0ac6 fix(engine): clean up failed spawns instead of leaking them for 3 hours
ad66061 docs(continuity): record load test results and wrap-up state
db28e05 docs(continuity): VPN to pod path fixed (flannel masquerade + return route)
f3198f7 docs(continuity): note VPN ingress findings and WARP requirement
