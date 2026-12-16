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
| 2026-12-16 | Remaining nodes being installed |

## Next

1. Install Ubuntu on all 4 nodes, enable DHCP on each, record their addresses.
2. While still on site: quick k3s bring-up (server on node 1, agents join) to
   learn the failure modes.
3. After 2027-01-03 (user back from vacation): finish multi-node k3s,
   `registries.yaml` mirror on every node, shared artifact storage, then the
   3x load test and the runbook.
