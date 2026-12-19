# Auto state (machine-written; do not edit)
- host: fedora
- time: 2026-12-19T06:12:27Z
- branch: event-prep-fixes
- head: b166bb2 docs(continuity): retest checklist for the patch round
## Changed files (staged or unstaged)
M  .continuity/DECISIONS.md
M  deploy/setup.sh
M  nexus-cli/config/config.go
M  nexus-installer/ISSUES.md
M  nexus-installer/internal/installer.go
?? docs/nexus-telemetry-plan.md
?? docs/nexus-telemetry-plan.tex
## Recent commits
b166bb2 docs(continuity): retest checklist for the patch round
e9ee8d9 feat: headless installer mode, build-context staging, binary URL override
93e7202 fix(installer): prepare CNI plugins and BuildKit, harden repo-root detection
cae0ac6 fix(engine): clean up failed spawns instead of leaking them for 3 hours
ad66061 docs(continuity): record load test results and wrap-up state
db28e05 docs(continuity): VPN to pod path fixed (flannel masquerade + return route)
f3198f7 docs(continuity): note VPN ingress findings and WARP requirement
2122218 docs(continuity): note copy button and duplicate-session fallback, orphan pod cleaned
