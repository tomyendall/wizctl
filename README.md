# wizctl — WiZ Local Control (Go)

A local-network web controller for WiZ smart bulbs. The application is a single Go executable: it serves its browser UI, discovers bulbs over UDP, sends commands directly to bulbs, and streams state changes over WebSockets. It has no Python, Node.js, npm, or third-party Go module dependencies.

## Requirements

- Go 1.23+ to build (not required to run the compiled binary)
- A host on the same LAN as the WiZ bulbs
- Local Control enabled for each bulb in the WiZ mobile app

## Build and run

```sh
go build -trimpath -o wizctl .
WIZCTL_ADDR=0.0.0.0 WIZCTL_PORT=8080 ./wizctl
```

Open `http://<host-ip>:8080`. UDP port 38899 must be available between the host and bulbs. Automatic discovery uses UDP broadcast. If broadcast discovery is unavailable, use **+ add by IP** to register a bulb directly. Saved bulbs default to `/var/lib/wizctl/bulb.json`; override with `WIZ_BULB_FILE`.

## Configuration

| Variable | Default | Purpose |
|---|---|---|
| `WIZCTL_ADDR` | `0.0.0.0` | HTTP listen address |
| `WIZCTL_PORT` | `8080` | HTTP listen port |
| `WIZ_BROADCAST_ADDR` | `255.255.255.255` | UDP discovery broadcast address |
| `WIZ_BULB_FILE` | `/var/lib/wizctl/bulb.json` | Persistent registered bulb list |

## API

- `GET /api/bulbs` — list bulbs
- `POST /api/bulbs/rescan` — force UDP discovery
- `POST /api/bulbs/add` — JSON `{"ip":"192.168.1.20"}`, validate and persist a bulb
- `GET /api/bulbs/{ip}/state` — current state
- `POST /api/bulbs/{ip}/power` — `{"on":true}`
- `POST /api/bulbs/{ip}/brightness` — `{"brightness":0..100}`
- `POST /api/bulbs/{ip}/color` — `{"r":0..255,"g":0..255,"b":0..255}`
- `POST /api/bulbs/{ip}/temp` — `{"kelvin":2200..6500}`
- `POST /api/bulbs/{ip}/scene` — `{"sceneId":1,"speed":10..200}`
- `GET /api/scenes` — built-in scene metadata
- `GET /ws/bulbs/{ip}` — WebSocket state updates

## Install as a system service

On Debian/Ubuntu, install Go 1.23+ and run:

```sh
sudo bash ./install.sh
```

The installer builds the executable, installs it under `/opt/wizctl`, creates a restricted service account, stores persistent state under `/var/lib/wizctl`, and enables `wizctl.service`. Configure the service in `/etc/default/wizctl`.

## Offline operation and network security

After Local Control is enabled, wizctl communicates directly with bulbs on the LAN over UDP. The application does not need internet access. Allow controller-to-bulb UDP port 38899 and UDP broadcast for discovery; manual IP registration does not need broadcast. Restrict the web interface to trusted LAN clients or put it behind an authenticated reverse proxy on untrusted networks.

**Implementation note:** WiZ device firmware varies. Verify discovery and every command against your particular bulbs before replacing a working installation. The scene catalogue is currently a built-in subset and may need extending for additional firmware-reported scene IDs.
