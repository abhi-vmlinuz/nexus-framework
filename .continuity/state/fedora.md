# Auto state (machine-written; do not edit)
- host: fedora
- time: 2026-12-13T08:45:00Z
- branch: main
- head: 4567a10 chore(continuity): engine and prod network policies deployed on nexus-vm
## Changed files (staged or unstaged)
M  .continuity/DECISIONS.md
M  deploy/network-policy-prod.yaml
M  nexus-engine/internal/k8s/client.go
?? analysis.zip
?? docs/nexus-telemetry-plan.md
?? docs/nexus-telemetry-plan.tex
## Recent commits
4567a10 chore(continuity): engine and prod network policies deployed on nexus-vm
801b690 docs(continuity): record nexus-vm as the current deployment host (D-032)
db33edc feat(security): per-user network policy for AttackBox isolation
ff58a1e feat(security): isolate AttackBox pods from the cluster and each other
f493972 Merge branch 'chore/update-progress-2026-12-12' into 'main'
06fdae0 chore(continuity): sync PROGRESS.md with main at 0b28584
0b28584 Merge branch 'feat/cluster-images-api' into 'main'
df53fa4 feat(admin): list node images for the environment image picker
