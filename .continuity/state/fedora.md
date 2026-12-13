# Auto state (machine-written; do not edit)
- host: fedora
- time: 2026-12-13T12:17:36Z
- branch: main
- head: 511988c fix(security): make egress the isolation gate and clean up user policies
## Changed files (staged or unstaged)
M  .continuity/DECISIONS.md
M  .continuity/PROGRESS.md
M  deploy/kali-slim/Dockerfile
?? analysis.zip
?? docs/nexus-telemetry-plan.md
?? docs/nexus-telemetry-plan.tex
## Recent commits
511988c fix(security): make egress the isolation gate and clean up user policies
4567a10 chore(continuity): engine and prod network policies deployed on nexus-vm
801b690 docs(continuity): record nexus-vm as the current deployment host (D-032)
db33edc feat(security): per-user network policy for AttackBox isolation
ff58a1e feat(security): isolate AttackBox pods from the cluster and each other
f493972 Merge branch 'chore/update-progress-2026-12-12' into 'main'
06fdae0 chore(continuity): sync PROGRESS.md with main at 0b28584
0b28584 Merge branch 'feat/cluster-images-api' into 'main'
