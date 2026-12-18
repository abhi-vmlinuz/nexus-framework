# Auto state (machine-written; do not edit)
- host: fedora
- time: 2026-12-18T19:15:57Z
- branch: event-prep-fixes
- head: 93e7202 fix(installer): prepare CNI plugins and BuildKit, harden repo-root detection
## Changed files (staged or unstaged)
M  nexus-cli/cmd/challenge.go
M  nexus-installer/ISSUES.md
M  nexus-installer/internal/installer.go
M  nexus-installer/main.go
?? docs/nexus-telemetry-plan.md
?? docs/nexus-telemetry-plan.tex
## Recent commits
93e7202 fix(installer): prepare CNI plugins and BuildKit, harden repo-root detection
cae0ac6 fix(engine): clean up failed spawns instead of leaking them for 3 hours
ad66061 docs(continuity): record load test results and wrap-up state
db28e05 docs(continuity): VPN to pod path fixed (flannel masquerade + return route)
f3198f7 docs(continuity): note VPN ingress findings and WARP requirement
2122218 docs(continuity): note copy button and duplicate-session fallback, orphan pod cleaned
726d71b docs(continuity): note double-spawn race and unreaped orphan pod
4ffac45 docs(continuity): note artifact filename and terminal paste nits
