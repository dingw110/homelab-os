# Site Configuration (`site.json`)

`homelab-agent` separates deployment-specific topology (IPs, domains, AP hardware, storage mounts, room labels, probe targets) from source code. At startup, the agent reads `<DataDir>/site.json`.

A synthetic template is provided in [site.example.json](site.example.json). Real site files MUST stay outside git and remain readable only by root (`chmod 600`).

---

## Configuration Schema

### 1. Host & Network Identity

| Field | Type | Description |
| --- | --- | --- |
| `hostName` | `string` | Display hardware/host name shown in telemetry (fallback: OS hostname / `"HomeLab Gateway"`). |
| `routerLabel` | `string` | Label for router-owned IPs in client/traffic views (default: `"主路由本机"`). |
| `gatewayIp` | `string` | Primary LAN gateway IPv4 address (e.g. `192.0.2.1`). Also added to `allowedHosts` and used for rescue listener binding. |
| `lanSubnet` | `string` | LAN CIDR block (e.g. `192.0.2.0/24`). Controls LAN trust scope, static DHCP validation, port-forward target validation, and WoL directed broadcast. |
| `modemIp` | `string` | Optional upstream optical modem management IP. |
| `rescuePort` | `int` | TLS port for the LAN-only rescue endpoint (default: `4443`, valid range `1..65535`). |

### 2. Host & Domain Policies

| Field | Type | Description |
| --- | --- | --- |
| `allowedHosts` | `string[]` | Hostnames/IPs permitted in HTTP `Host` / `Origin` checks (anti-DNS-rebinding). Loopback (`127.0.0.1`, `localhost`, `::1`) is always allowed. |
| `speedHosts` | `string[]` | Dedicated speedtest virtual hosts (automatically included in `allowedHosts`). |
| `privateDomains` | `string[]` | Internal/private root domains excluded from external DNS/analytics classification. |
| `protectedDomains` | `string[]` | Domains protected against accidental local DNS rewrites (`homeassistant.local`, `localhost`, `local`, plus `allowedHosts` and `speedHosts` are always included). |

### 3. Wireless Infrastructure (`apNodes`, `switches`, `infraMacs`, `infraMacMasks`)

- `apNodes[]`: Managed APs and Mesh satellites.
  - `id`, `name`, `model`, `ip`, `mac`, `isMesh`, `location`
  - `sshHost`, `sshUser`, `sshKeyPath`: SSH coordinates used for radio telemetry on the primary AP (Xiaomi firmware: `trafficd`, `iwinfo`). Without `sshKeyPath` the AP is not polled.
  - `source`, `passwordFile`: read the primary AP through another interface than SSH, see [TP-Link Deco](#tp-link-deco).
  - `radioMacPrefix`: Lowercase substring identifying BSSIDs belonging to this AP.
  - `uplinkNode`, `uplinkBand`, `uplinkSsid`: Topology edge metadata.
  - `radios[]`: Maps wireless interface names (`ifname` exact match or `ifnamePrefix` prefix match) to `uplinkNode`, `band` (`5g` / `2.4g` / `iot`), and `ssid`.
  - `switch`: ID of the switch this AP is plugged into. Drawn in the topology only; it never overrides the measured backhaul.
- `switches[]`: Switches to draw in the topology. An unmanaged switch cannot be detected, so describe the cabling here. Without this list every AP hangs off the gateway.
  - `id`, `name`
  - `uplinkNode`: ID of the switch above it. Empty, unknown or circular values mean the gateway.
  - `wiredClients`: Draw wired devices whose position is unknown under this switch instead of the gateway. The first switch with it wins.
- `infraMacs[]`: Additional infrastructure device MACs excluded from regular client controls.
- `infraMacMasks[][2]`: `[mask, expected]` 6-byte MAC bitmask pairs identifying multi-BSSID AP radios.

#### TP-Link Deco

Set `"source": "deco"` on the first non-mesh entry and restart the agent to read a Deco mesh through the web API of its main unit. The SSH fields and `radios` are ignored.

```json
"apNodes": [
  { "id": "deco-main", "name": "Deco A", "model": "Deco X60", "ip": "192.0.2.11", "mac": "02:00:00:00:01:01",
    "source": "deco", "passwordFile": "/path/to/dataDir/deco.key" },
  { "id": "deco-b", "name": "Deco B", "model": "Deco X60", "ip": "192.0.2.12", "mac": "02:00:00:00:01:02", "isMesh": true }
]
```

- **Main unit**: `ip` must be the main unit, since a satellite only lists its own clients. Give it a fixed address. Traffic to it is plain HTTP with the encryption of the Deco web page on top; units that redirect to HTTPS are not supported.
- **Satellites**: list every unit with its `ip` and `mac`. Clients of a unit that is missing here show no AP, and the unit itself is treated as an ordinary device. Leave `uplinkNode`, `uplinkBand` and `uplinkSsid` out to show the measured backhaul.
- **`passwordFile`**: a file that holds only the owner password of the TP-Link account. A manager account can't sign in. Create it with `umask 077` so the password never sits in a readable file; the agent refuses anything that group or others can access. A name ending in `.key` also keeps it out of the file browser and out of git.
- **One owner session**: Deco allows a single owner session. The agent signs in once and keeps the session. Signing in to the Deco app as owner ends it, and the agent then waits 3 minutes before it signs in again, which in turn signs the app out. If it loses the session again within 10 minutes, the wait doubles, up to 24 minutes. For everyday use of the app, add a manager account.
- **Polling**: the next read starts 10 to 30 seconds after the last one finished, later when the mesh answers slowly, so live rates lag behind those of the gateway.
- **While waiting**, devices keep the AP and band last seen, for up to an hour, without the AP's live rates. A refused password is not tried again until the file changes, because Deco locks the login after repeated failures.
- **Not reported by Deco**: signal, SNR, link rate, connection time and traffic totals per client, SSID, channel, noise and neighbors. These stay empty, and the floor plan walk test is refused. Roaming events need an SSID and are not recorded either.

### 4. Floorplan Room Presence (`roomPresence`)

Map of keyword/area name to `{ "roomId", "roomName", "order" }`. Longer keys are matched before shorter substrings when mapping Home Assistant entities to floorplan rooms.

### 5. File Browser Roots (`driveRoots`)

Array of storage volumes exposed to the Drive API (`/api/v1/files/*`) and Samba path validation:

| Field | Type | Description |
| --- | --- | --- |
| `key` | `string` | Stable root ID (e.g. `nvme`, `sata`). |
| `label` | `string` | Primary UI display title. |
| `subtitle` | `string` | Secondary UI description. |
| `path` | `string` | Absolute mount path (e.g. `/mnt/nvme-docker`). |
| `filesystem` | `string` | Filesystem hint (`ext4`, `exfat`, `vfat`, etc.; `exfat`/`vfat` triggers case-insensitive rename conflict checks). |
| `requireMount` | `bool` | When `true`, writes refuse to proceed unless `path` is actively mounted. |

When `driveRoots` is omitted, Drive defaults to an empty root list (fail-closed) rather than hardcoding host mount points.

### 6. Storage Mounts & Router Data Directory (`storageMounts`)

| Field | Type | Description |
| --- | --- | --- |
| `primaryMount` | `string` | Primary application/Docker volume mount point (e.g. `/mnt/nvme-docker`). Used for mount readiness checks, Samba allowlist (subdirectories only, excluding `apps`/`caddy`/`docker`/`homelab`), and storage telemetry. |
| `secondaryMount` | `string` | Secondary bulk/HDD volume mount point (e.g. `/mnt/sata-data`). Never stat'd for symlink checks during Samba validation to avoid waking spun-down disks. |
| `overlayMount` | `string` | Router system overlay mount (e.g. `/overlay`). |
| `primaryBlockDev`, `secondaryBlockDev`, `overlayBlockDev` | `string` | Block device paths for I/O and disk health telemetry. |
| `primaryFs`, `secondaryFs`, `overlayFs` | `string` | Filesystem labels for display. |
| `primaryLabel`, `secondaryLabel`, `overlayLabel` | `string` | Human-readable volume titles. |
| `primaryRole`, `secondaryRole`, `overlayRole` | `string` | Short role descriptions. |
| `routerDataDir` | `string` | Canonical persistent data directory passed via `-data` on the installed router (e.g. `/mnt/nvme-docker/apps/hl-home`). It does not turn router mode on by itself. |

#### Router mode (`routerMode`)

Only the Linux service running at `/usr/local/bin/homelab-agent` with `-data` equal to `storageMounts.routerDataDir` (default `/var/lib/homelab-agent`) can enable installed-router features including rescue, guardian recovery, policy reconciliation and Samba writes. Neither `routerMode`, `HOMELAB_ROUTER_MODE` nor init script arguments grant these privileges. The service requires the cpu, memory and pids cgroup controllers.

`countryDb`, `haStorageDir` and everything else that is only read work the same in both modes.

### 7. Home Assistant & Probes

| Field | Type | Description |
| --- | --- | --- |
| `haRecorderDb` | `string` | Path to Home Assistant SQLite recorder database (read-only). |
| `haStorageDir` | `string` | Path to Home Assistant `.storage` directory (read-only). |
| `probeTargets.localUrl` | `string` | Local gateway URL/host:port probed by guardian. |
| `probeTargets.externalHost` | `string` | Domain resolved through `localDns` during guardian verification. |
| `probeTargets.extraTcp` | `string[]` | Extra `host:port` TCP targets probed by guardian. |
| `probeTargets.localDns` | `string` | Local DNS server address for guardian resolution checks (default `127.0.0.1:53`). |
| `probeTargets.pingHosts` | `string[]` | Public IP addresses pinged to tell whether the line is up, the first one also gives the WAN latency. Names and LAN addresses are ignored; `1.1.1.1` and `8.8.8.8` are asked when these stay silent (shorthand array form `["198.51.100.53"]` is also accepted). |
| `probeTargets.proxyGroups` | `string[]` | Mihomo groups whose current exit is shown in the latency panel (default `["GLOBAL"]`). |
| `speedNodeLabel` | `string` | Display label for WAN speedtest node (default `"外网测速节点"`). |
| `countryDb` | `string` | Absolute path of a local MaxMind-format country database (`.mmdb`, at most 24 MB) for the traffic regions. Without it, or when it cannot be read, the agent uses the copy kept by Nikki, then the one kept by OpenClash. OpenClash's default "lite" file only knows addresses in China, so everything else stays unlocated: pick a full database there or name one here. Nothing is downloaded. |

### 8. Speed Test & Proxy View (`speedTest`, `proxyView`)

All optional. Without them the agent picks a nearby server and the UI lists every group the same way.

| Field | Type | Description |
| --- | --- | --- |
| `speedTest.serverId` | `string` | Preferred Speedtest server ID. Empty means automatic. |
| `speedTest.preferredRegions` | `string[]` | City or region words, in any language, preferred when the first server fails. |
| `speedTest.proxyGroup` | `string` | Mihomo selector the proxy speed test runs through. |
| `proxyView.expandedGroups` | `string[]` | Groups opened by default. |
| `proxyView.hiddenGroups` | `string[]` | Helper groups folded away from the main list. |
| `proxyView.nodeProviders` | `object` | Word in a node name mapped to the hosting provider shown next to it. |

### 9. Containers (`containers`)

Map of container name to `{ "role", "webUrl" }`: a short description and the address its "open" button uses.

### 10. Rescue Interface (`escapeInterface`)

A physical LAN port, such as `eth5`, that device policies never restrict, so a wired computer there can always reach the console. Leave empty when you have no spare port.

### 11. Exit Autopilot (`autopilot`)

Off until both lists are filled in. It only switches Mihomo selectors that you name here.

- `hosts[]`: one per exit server. `groupName` is a selector holding that server's protocols, `tier` is `core` or `bulk`. Each `protocols[]` entry names the proxy (`nodeName`), a group containing only that proxy (`probeGroup`), and the local listener bound to that group (`port`).
- `lanes[]`: one per selector to manage. `priorityHosts` lists host groups in order of preference. `allowPublic` permits an entry that is not a managed host, `syncWithCore` follows the `core` lane, and `pinnedHost` keeps the lane on one host once it is there.

---

## Fail-Closed Semantics

### Missing `site.json`

When `<DataDir>/site.json` does not exist:

1. `config.Load` logs a warning and returns `config.Default()`.
2. `ContainsLANIP` trusts **only** loopback (`127.0.0.0/8`, `::1/128`) and Tailscale CGNAT (`100.64.0.0/10`) — never wildcard RFC 1918 subnets.
3. `IsLANHostIP` returns `false` (blocking port-forward/static-DHCP LAN targets until `lanSubnet` is configured).
4. `IsAllowedHost` allows **only** loopback (`127.0.0.1`, `localhost`, `::1`) to prevent DNS rebinding.
5. `drive.RootsFromSite` returns an empty slice, and `validateSambaPath` rejects all paths until `storageMounts` or `driveRoots` is configured.
6. If the router data directory is omitted, the installed service checks against the default directory above.

### Corrupt `site.json`

When `<DataDir>/site.json` exists on disk but fails to read or parse as JSON:

1. `config.Load` logs the parse/read error and returns `config.Default()` with `Corrupt = true` and `CorruptReason` populated.
2. `ContainsLANIP` and `IsLANHostIP` return `false` for all addresses (including loopback/Tailscale).
3. `IsAllowedHost` restricts access strictly to loopback (`127.0.0.1`, `localhost`, `::1`).
4. Fix the JSON syntax error (validate with `jq . <DataDir>/site.json`) and restart `homelab-agent`.

---

## Authentication (`auth.json`)

The first installation asks for a password. By hand, on the gateway: `printf %s "$PASSWORD" | homelab-agent --init-auth -out <DataDir>/auth.json`. Until it exists, or if it is damaged, the console stays locked. To turn authentication off on purpose, write `{"enabled": false}`. A file damaged while the agent runs keeps the last good login, or locks the console if authentication was off.

To reset a lost password, run `--init-auth` again. It writes a new file: everybody is signed out, trusted devices and custom session times are gone and have to be added again, and Caddy needs the new secret. Copy `proxySecretHex` to `HL_PROXY_SECRET` in `.env`, then run `docker compose up -d --force-recreate caddy-tls`.

## Hardware Limits

Restart the agent after changing these settings. Use [site.example.json](site.example.json) for ordinary routers with `wan`. For a modem reporting `USB` and `USBv6`, copy [site.example.5g.json](site.example.5g.json) instead. Both examples leave the following capabilities locked by default.

- `proxyReadOnly` defaults to `true` even when null. It is a guard rail against accidental changes. It provides no security boundary. Only explicit `false` enables normal proxy mutations, group delay tests, autopilot automation and proxy speed tests.
- `proxyDelayTest` defaults to `"off"` in read-only mode. `"leaf"` allows a single POST to `/api/v1/mihomo/delay` with `{"proxy":"Example Node"}`. The agent checks live adapter metadata and probes only recognized leaf types at `/proxies/<name>/delay`. Group and bulk tests remain forbidden. The overview’s group-based latency probe reports unavailable. Writable mode keeps the existing group and bulk behavior.
- `wanReconnect` defaults to `"off"`. Only `"ifup"` permits a confirmed reconnect on the telemetry interface. This can disconnect remote access. The audit event includes the interface name.
- `cronWrites` defaults to `false`. Enabling writes allows arbitrary root commands that can bypass proxy restrictions. Reading schedules remains available.
- `mcpEnabled` defaults to `false` and blocks `/mcp` independently of authentication settings. Enabling it still requires the existing MCP authorization and creates no tokens.
- `publicIpLookup` defaults to `false`. Enabling it allows the ISP resolver to send the public WAN IPv4 address to `ipwho.is` and potentially `rdap.apnic.net`.
- Local Wi-Fi clients use `2.4g` and `5g`. The two-band client contract groups 6 GHz with 5 GHz for filters, MCP and SNR history. Radio telemetry retains the exact `6 GHz` label. Client data alone cannot distinguish the two high bands.
- Set `wanInterface` to the netifd logical interface used for status and reconnect (for example, `"USB"` for a 5G modem). The key must be spelled `wanInterface`; other names such as `wan` are ignored. When it is missing or empty, the agent uses the interface holding the IPv4 default route with the lowest metric, skipping tunnels, interfaces that are down and unplugged ports. It assumes `wan` when there is no such route. A configured interface that is down or unplugged gives way to the default route in the same manner, but reconnect still acts on the configured one. Set `wan6Interface` to the logical interface reporting delegated prefixes (for example, `"USBv6"`). An explicit name selects only that interface. When omitted or empty, custom uplinks use the first interface with a usable delegated prefix on the same routed device, in order `<uplink>6`, `<uplink>_6`, then `<uplink>v6`. An uplink named `wan` accepts only `wan6` and `wan_6` with equal priority. Both names are case-sensitive and must match `^[A-Za-z0-9_][A-Za-z0-9_.-]{0,14}$`. The firewall zone remains `wan`.
- WAN telemetry reads the uplink from the netifd interface dump. An uplink on a `wwan*` or `rmnet*` device, or using a modem protocol such as `qmi`, is shown as `5G (<name>)`. Telemetry uses `l3_device` for port counters, routed traffic and address tracking, except for PPPoE, which uses the physical `device` for port counters. If `l3_device` is empty, port counters fall back to `device`. LAN remains `br-lan`. The chassis drawing shows `eth0` to `eth5`.
- Usage and SMART views expect the `driveRoots` keys `nvme` and `sata`.
- Daily totals and schedules use Beijing time (UTC+8).

---

## Deployment Checklist

1. Copy the template to the router's persistent data directory (matching `-data` in `/etc/init.d/homelab-agent`):
   ```sh
   cp site.example.json /path/to/dataDir/site.json
   chmod 600 /path/to/dataDir/site.json
   chown root:root /path/to/dataDir/site.json
   ```
2. Edit `/path/to/dataDir/site.json` with your real deployment values:
   - `gatewayIp`, `lanSubnet`, `allowedHosts`, `speedHosts`, `privateDomains`, `protectedDomains`
   - `apNodes`, `infraMacs`, `infraMacMasks`, `roomPresence`
   - `driveRoots` and `storageMounts` (including `primaryMount`, `secondaryMount`, and `routerDataDir`)
   - `haRecorderDb`, `haStorageDir`, `probeTargets`, `speedNodeLabel`
3. Verify JSON validity before starting:
   ```sh
   jsonfilter -i /path/to/dataDir/site.json -e '@.storageMounts.routerDataDir'
   ```
4. Confirm `/etc/init.d/homelab-agent` passes `-data` equal to `storageMounts.routerDataDir`. For `homelab-guardian`, either set `HOMELAB_DATA_DIR=/path/to/dataDir` in `/etc/init.d/homelab-guardian` or ensure `/etc/init.d/homelab-agent` specifies `-data` so guardian can auto-discover `site.json`.
5. Restart services and verify protection is active:
   ```sh
   /etc/init.d/homelab-guardian restart
   /etc/init.d/homelab-agent restart
   curl -fsS http://127.0.0.1:4180/api/v1/health
   cat /proc/$(pidof homelab-agent)/cgroup
   ```
6. Ensure `site.json` is listed in `.gitignore` and never committed to git.

## Local Wi-Fi

With no entries in `apNodes`, the agent reads local AP radios and associated clients’ signal levels with `iwinfo`. If discovery fails or returns no APs, it uses `iw dev` and per-interface station dumps. Local and external AP collection cannot be combined. Any configured AP entry disables local polling. Floorplan walk tests require an external Xiaomi AP with SSH and a supported wireless interface. Configured Xiaomi and Deco sources retain their existing collection paths.

## Listen address

The agent listens on loopback by default. To bind to the gateway’s Tailscale address, add `-listen 100.x.y.z:4180` to the agent startup command. Replace the placeholder with the local Tailscale address and add it to `allowedHosts` in `site.json` (for example, `"allowedHosts": ["100.x.y.z"]`). Include any hostname used by the browser too, without a port, to avoid HTTP 403. The agent retries an unassigned listen address for up to 60 seconds before exiting. This is a command-line flag, separate from `site.json`.

## Local router status

The hardware radio tab requests `GET /api/v1/router/status` while visible. So does the gateway page, once for the H5000M cutaway and the WWAN port together, when it shows either. Local Wi-Fi and LAN DHCP status need no extra configuration. The modem panel and all qmodem calls are disabled by default. To enable the panel, set the following in `site.json` using the router's qmodem section identifier.

```json
{"modem":{"backend":"qmodem","section":"2_1"}}
```

Only the exact backend `qmodem` with a section of 1–64 ASCII letters, digits or underscores enables collection. The agent serializes seven read calls with a two-second timeout each, seven seconds in total, and caches the status for ten seconds. Traffic counters come directly from qmodem. Band lists show the configured selections.

The status holds the last four IMEI digits only. `GET /api/v1/router/imei` reads the full number from qmodem when someone clicks it. It is never cached, stored or logged. The endpoint needs a signed-in session or a whitelisted device, rejects API tokens, and returns 403 while no admin password is set (`--init-auth`).

### Signal bars

A cellular port (`wwan*` or `rmnet*`) shows signal bars instead of a socket. They use the 5G carrier when there is one, otherwise LTE. RSRP and SINR are rated separately and the lower rating counts:

| Bars | RSRP | SINR |
| --- | --- | --- |
| 4 | ≥ -85 dBm | ≥ 20 dB |
| 3 | ≥ -95 dBm | ≥ 13 dB |
| 2 | ≥ -105 dBm | ≥ 5 dB |
| 1 | ≥ -115 dBm | ≥ 0 dB |
| 0 | lower | lower |

With one value missing the other decides. With both missing, the port down or the last read failed, all bars are grey and the signal counts as unknown. The thresholds are `SIGNAL_BARS` in `src/features/hardware/cellularSignal.ts`.

## Gateway illustration

Use `"deviceModel":"h5000m"` or `"deviceModel":"n150"` at the top level. Omitted or `"auto"` detects H5000M from OpenWrt's `/tmp/sysinfo/model` and otherwise uses N150. Unknown settings use N150. Modem collection still requires the separate modem configuration.

The H5000M cutaway shows the fan level as a percentage of the `pwmfan` duty, or of the fan's cooling steps when no duty is exposed. The board has no tachometer. The sockets and the five LEDs are illustrative and carry no status. The modem artwork follows the manufacturer and model reported by qmodem.
