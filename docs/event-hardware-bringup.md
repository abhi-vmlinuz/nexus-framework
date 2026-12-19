# Event hardware bring-up (4 nodes)

_Status: in progress. Started 2026-12-16 while the nodes are physically
accessible (they are not reachable again until 2027-01-03)._

## Hardware

- 4 x nodes, 32 GB RAM each (CPU cores and disk still to be recorded)
- 1 x 24-port switch, patch cables
- College wall LAN ports as the intended uplink

## Findings

### Wired uplink is not reachable (2026-12-16)

- Wall ports in the room and in the lab give **link but no DHCP lease**, to the
  laptop or to a node, with or without the switch.
- A static probe against the portal subnet (`172.16.0.20:8090`) also failed.
- Most likely the ports need MAC registration / 802.1X / VLAN access from
  college IT. This is part of the pending IT request email.

### Workaround: laptop as uplink

- Laptop WiFi provides internet; its wired interface is in NetworkManager
  `shared` mode on `10.99.0.1/24` (deliberately not `10.42.0.0/16`, which is
  the k3s pod CIDR).
- The switch connects the laptop and the nodes; dnsmasq serves DHCP
  (`10.99.0.10-254`) and NAT forwards through WiFi.
- Node 1 got `10.99.0.143`; `sshd` is reachable from the laptop.

## Progress

| Date | What |
|---|---|
| 2026-12-16 | Ubuntu installed on node 1, wired switch + laptop uplink working, SSH to node 1 |
| 2026-12-16 | 3 of 4 nodes configured on the switch: 10.99.0.143, 10.99.0.66, 10.99.0.91 (DHCP - addresses may change) |
| 2026-12-17 | Final node configured: node4 = 10.99.0.20. All 4 nodes on the switch. Link on the laptop side is 100 Mb/s (cable/port), worth upgrading to 1 Gb before load testing |

## Tools to install on each node (Ubuntu)

### Base - all 4 nodes

```bash
sudo apt update
sudo apt install -y \
  curl wget jq git unzip rsync ca-certificates gnupg \
  iptables ipset wireguard-tools \
  openssl ethtool bash-completion \
  openssh-server \
  htop tmux ncdu
```

`k3s`, `nerdctl`, `buildkitd` and `kubectl` are installed by `nexus-installer`
(`kubectl` is symlinked to `k3s`), so they are not in the list.

Kernel prerequisites for k3s:

```bash
sudo modprobe br_netfilter
printf 'net.bridge.bridge-nf-call-iptables = 1\nnet.bridge.bridge-nf-call-ip6tables = 1\nnet.ipv4.ip_forward = 1\n' | sudo tee /etc/sysctl.d/90-nexus-k8s.conf
sudo sysctl --system
```

Also recommended on each node:

- Disable swap (`sudo swapoff -a`, comment the swapfile line in `/etc/fstab`)
  so pod memory accounting stays predictable.
- Keep `ufw` off, or open k3s ports (6443/tcp, 8472/udp, 10250/tcp,
  51820/udp, 5000/tcp registry, 8081/tcp engine, 3000/tcp webapp) before enabling it.
- Check time sync: `timedatectl` should show "System clock synchronized: yes"
  (TLS and WireGuard handshakes care).

### Only on the node that runs the rlabz-ctf webapp

```bash
sudo apt install -y docker.io docker-compose-v2
```

(Postgres and the registry proxy run as compose containers there; Judge0 is
not deployed - D-022 in `rlabz-ctf`.)

### Only if artifacts use NFS

```bash
# every node
sudo apt install -y nfs-common
# the node that exports the artifact root
sudo apt install -y nfs-kernel-server
```

## Progress (cluster)

- 2026-12-17: multi-node k3s is up on all 4 nodes via Ansible (playbooks in
  ~/nexus-private/setup-nodes/ansible): node1 control-plane, node2-4 agents,
  all Ready (k3s v1.37.3).
- Known quirk: k3s picked the temporary 10.99.x addresses as node INTERNAL-IP
  instead of the 172.16.9.x college ones. Pin node-ip in
  /etc/rancher/k3s/config.yaml before the event.

## Before the event

- **Pre-pull images on every node**: a first-time pull of the AttackBox or a
  challenge image can exceed the engine's 90s pod-IP timeout and the spawn
  fails with 503 (seen 2026-12-17 with nexus-kali-slim). On each node run e.g.
  `sudo k3s crictl pull localhost:5000/<image>:<tag>` for every image the
  event will use (env image + all challenge images) once the registry is
  populated.
- **Tell participants to disable Cloudflare WARP** (or any VPN/Traffic
  proxy) before connecting to the Nexus WireGuard VPN: WARP intercepts TCP
  traffic and connections to session pods get refused (seen 2026-12-17;
  ping still works, so it looks like a pod problem but is not).
- **DNS**: ask campus IT to add an A record for the web app (something like
  `ctf.rlabz.<college-domain>` -> 172.16.9.99) on the college DNS
  (172.16.6.1). Without it participants use the plain IP
  (http://172.16.9.99/). If a domain is adopted, update CORS_ORIGINS and
  VITE_NEXUS_URL in the rlabz-ctf .env (frontend rebuild needed for the
  baked-in URL).

## Next

1. Install Ubuntu on all 4 nodes, enable DHCP on each, record their addresses.
2. While still on site: quick k3s bring-up (server on node 1, agents join) to
   learn the failure modes.
3. After 2027-01-03 (user back from vacation): finish multi-node k3s,
   `registries.yaml` mirror on every node, shared artifact storage, then the
   3x load test and the runbook.
