# Homelab for the reTerminal E1003

Open **preview.html** on your computer for an offline sample. It contains fictional data and needs no credentials. The layout fits an 1872 × 1404 landscape page. Your server runs the Go program. Tesserae renders its HTML and the display fetches a frame on Wi-Fi. No Home Assistant, database or custom ESP32 build is required.

## 1. Test the page

With Go 1.23 or later, run the following from the extracted folder.

    go test ./...
    go run .

Open http://127.0.0.1:8080/ and look for SAMPLE DATA. Stop with Control-C. You can edit dashboard.html, then restart Go to rebuild the embedded template. Regenerate the offline sample with `go run . -preview > preview.html`.

Alternatively, use Docker Compose v2 on the machine where you want to host the dashboard.

    cp .env.example .env
    chmod 600 .env
    docker compose up -d --build
    curl -fsS http://127.0.0.1:8080/ | grep 'SAMPLE DATA'

The default port binding is local to the host. Only run the copy command on first setup. Docker Compose reads .env automatically. Native Go reads exported environment variables only.

## 2. Connect one source at a time

Edit .env on the server and change MODE to live. Replace the example hostnames and ports with actual internal addresses reachable from the container. Include a reverse proxy path prefix if needed. Use trusted HTTPS URLs when available. The client rejects redirects. Keep tokens in .env and out of URLs, screenshots and version control. Docker administrators can inspect container environment variables.

1. Set RADARR_URL and RADARR_KEY first. Look in Radarr under Settings → General → Security. Set DISK_SOURCE=RADARR. Run `docker compose up -d` after each configuration change. Compare the movies with Activity → History and the paths with System → Status. Other columns can remain unconfigured.
2. Add SONARR_URL and SONARR_KEY from Sonarr's General settings. Confirm a recent episode number. Switch DISK_SOURCE to SONARR if it sees more useful mounts.
3. Set PLEX_URL and PLEX_TOKEN. See [Plex's token guide](https://support.plex.tv/articles/204059436-finding-an-authentication-token-x-plex-token/). Leave PLEX_SECTION blank for the first movie library or supply a numeric movie section ID. Check the list against Recently Added in that library.

The dashboard uses GET requests. Plex sorts by the date added to the library. Radarr and Sonarr show download imports, including upgrades. A grab, failure or queued item is excluded. Plex scans and imports can happen at different times. Long titles are truncated to one line.

The storage row queries /api/v3/diskspace on one service. It shows up to three paths with the highest percentage used. Optionally set DISK_PATHS to exact comma-separated paths as seen by that service, such as /movies,/downloads. Shared volumes may appear under multiple paths. Do not add their capacities together. For other servers, add a separate collector for host filesystem metrics.

## 3. Put it on e-paper

1. On a trusted LAN, set BIND_IP to the Docker host's private IPv4 address and run `docker compose up -d`. Check http://HOST-IP:8080/ from your Mac, replacing HOST-IP with that address. This page has no login. Restrict access to your trusted clients and the rendering server. Keep both services off the public internet.
2. Follow the [Tesserae Docker guide](https://docs.tesserae.ink/install/docker/) in a **separate directory**. Set its admin password promptly. Open http://HOST-IP:8765/ and follow the [Seeed E1003 walkthrough](https://wiki.seeedstudio.com/reterminal_e10xx_tesserae/). Flashing replaces the existing firmware. Save any current setup you want to restore first.
3. Use desktop Chrome or Edge, a USB-C data cable and [the flasher](https://tesserae.ink/flash). Select E1003, connect it to 2.4 GHz Wi-Fi and configure the Tesserae server address on port 8765. Test the built-in clock first.
4. Create a landscape dashboard with one full-size [Webpage widget](https://docs.tesserae.ink/widgets/gallery/) set to http://HOST-IP:8080/. Minimize padding. Check the rendered preview and push it to the panel. Start with a 10-minute interval in Lineups. Use the panel refresh button to test a manual update.

## Troubleshooting

- **Blank widget** — Test the URL from the Tesserae host. Use the LAN address, check VLAN rules, and ensure embedding is allowed. The Go page needs no JavaScript. A proxy can block framing.
- **401 or 403** — Check the key and base URL. For a redirect, enter the final service URL directly. For connection failures check DNS, port and TLS trust from the container.
- **Stale data** — The timestamp is the collection time. The server fetches on request, reusing each result for one minute. A browser reloads every ten minutes. The panel follows its own Tesserae schedule. A disconnected e-paper screen may keep its last frame.
- **Changing the design** — Edit dashboard.html and run `docker compose up -d --build`. Add a new collector alongside plex() or history() in main.go. Use main_test.go to simulate its response before connecting hardware.
- **Stop** — Run `docker compose down` in the project directory. Your .env stays on disk.
