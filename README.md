# Homelab for the reTerminal E1003

![Dashboard with weather, market tiles, recently added Plex movies and TV, Docker service health and storage usage](docs/dashboard.png)

*Sample data at the panel's native 1872 × 1404 resolution.*

Open **preview.html** on your computer for an offline sample. It contains fictional data and needs no credentials. The layout fits an 1872 × 1404 landscape page. Your server runs the Go program. Tesserae renders its HTML and the display fetches a frame on Wi-Fi. No Home Assistant, database or custom ESP32 build is required.

## 1. Test the page

With Go 1.23 or later, run the following from the extracted folder.

    go test ./...
    go run .

Open http://127.0.0.1:8080/ and look for SAMPLE DATA. Stop with Control-C. You can edit dashboard.html, then restart Go to rebuild the embedded template. Regenerate the offline sample with `go run . -preview > preview.html`. To refresh the screenshot above on macOS with Chrome:

    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new --hide-scrollbars \
      --window-size=1872,1404 --screenshot="$PWD/docs/dashboard.png" "file://$PWD/preview.html"

Alternatively, use Docker Compose v2 on the machine where you want to host the dashboard.

    cp .env.example .env
    chmod 600 .env
    docker compose up -d --build
    curl -fsS http://127.0.0.1:8080/ | grep 'SAMPLE DATA'

The default port binding is local to the host. Only run the copy command on first setup. Docker Compose reads .env automatically. Native Go reads exported environment variables only.

## 2. Connect one source at a time

Edit .env on the server and change MODE to live. Replace the example hostnames and ports with actual internal addresses reachable from the container. Include a reverse proxy path prefix if needed. Use trusted HTTPS URLs when available. The client rejects redirects. Keep tokens in .env and out of URLs, screenshots and version control. Docker administrators can inspect container environment variables.

1. Set PLEX_URL and PLEX_TOKEN. See [Plex's token guide](https://support.plex.tv/articles/204059436-finding-an-authentication-token-x-plex-token/). The Movies and TV columns use the first movie and TV library. Set PLEX_SECTION or PLEX_TV_SECTION to a numeric section ID to choose another. Compare the lists with Recently Added in Plex. TV episodes are grouped by show, so a season pack shows as one row such as "S02E01 + 9 more".
2. Set RADARR_URL and RADARR_KEY for the storage row. Find the key in Radarr under Settings → General → Security. It queries /api/v3/diskspace and shows up to three paths with the highest percentage used. Set DISK_SOURCE=SONARR with SONARR_URL and SONARR_KEY if Sonarr sees more useful mounts. Optionally set DISK_PATHS to exact comma-separated paths, such as /movies,/downloads. Shared volumes may appear under multiple paths. Do not add their capacities together.
3. Services are read from Docker. See below.
4. Markets work without credentials. See below.

Run `docker compose up -d` after each configuration change. The dashboard uses GET requests only. Each source fails independently, with its message shown in place of its content. Long titles and episode details are truncated with an ellipsis to fit their column.

### Service health

The Services column lists containers with their Docker state and healthcheck result. A filled dot is healthy. A hollow dot is running with no healthcheck defined. A half dot is starting, paused or created. An inverted row with a cross is unhealthy, restarting, stopped or missing.

Compose starts a [docker-socket-proxy](https://github.com/Tecnativa/docker-socket-proxy) that allows only container reads, so the dashboard never mounts the Docker socket itself. It is reachable only on the Compose network. List the containers you care about in SERVICES using their container names, optionally with a label, e.g. `plex=Plex,radarr=Radarr`. A listed name that is not found shows as Missing. Leave SERVICES blank to show every container, problems first.

For containers on other machines, run the same proxy there with `CONTAINERS=1`, publish port 2375 on that host's private address only, and add it to DOCKER_HOSTS, e.g. `http://docker-proxy:2375,http://hl-pirate.internal:2375`. Firewall that port to the dashboard host. Container reads expose container configuration, including environment variables, to anything that can reach the proxy.

Many images, including the linuxserver.io Radarr and Sonarr images, define no healthcheck and so show only Running. Add one in that service's compose file to get a real health result, for example:

    healthcheck:
      test: ["CMD", "curl", "-fsS", "http://localhost:7878/ping"]
      interval: 1m
      timeout: 5s
      retries: 3

Use port 8989 for Sonarr, 9696 for Prowlarr and `http://localhost:32400/identity` for Plex.

### Markets

MARKETS lists up to five [Yahoo Finance](https://finance.yahoo.com/) symbols with optional labels. The default shows the Dow (`^DJI`), Nasdaq Composite (`^IXIC`), S&P 500 (`^GSPC`), Capital One (`COF`) and Alphabet (`GOOGL`). Each tile shows the last price, the change from the previous close, and an intraday line against a dashed previous-close baseline. A falling tile has its change inverted for contrast in grayscale. Quotes are delayed and come from an unofficial endpoint that may change or rate-limit without notice. Leave MARKETS blank to hide the strip.

### Optional weather

In live mode, set `WEATHER_LAT` and `WEATHER_LON` to decimal coordinates (negative longitude west of Greenwich). Use a nearby town center for approximate location. Set `TZ` to the matching time zone, such as `America/Chicago`. Temperatures default to Fahrenheit. Set `WEATHER_UNIT=C` for Celsius. Apply with `docker compose up -d --build`.

The server sends the coordinates to [Open-Meteo](https://open-meteo.com/) for current conditions, today's high and low, and the highest hourly precipitation probability today. Leave both coordinates blank to disable requests. Weather failures leave the other sections available.

## 3. Put it on e-paper

1. On a trusted LAN, set BIND_IP to the Docker host's private IPv4 address and run `docker compose up -d`. Check http://HOST-IP:8080/ from your Mac, replacing HOST-IP with that address. This page has no login. Restrict access to your trusted clients and the rendering server. Keep both services off the public internet.
2. Follow the [Tesserae Docker guide](https://docs.tesserae.ink/install/docker/) in a **separate directory**. Set its admin password promptly. Open http://HOST-IP:8765/ and follow the [Seeed E1003 walkthrough](https://wiki.seeedstudio.com/reterminal_e10xx_tesserae/). Flashing replaces the existing firmware. Save any current setup you want to restore first.
3. Use desktop Chrome or Edge, a USB-C data cable and [the flasher](https://tesserae.ink/flash). Select E1003, connect it to 2.4 GHz Wi-Fi and configure the Tesserae server address on port 8765. Test the built-in clock first.
4. Create a landscape dashboard with one full-size [Webpage widget](https://docs.tesserae.ink/widgets/gallery/) set to http://HOST-IP:8080/. Minimize padding. Check the rendered preview and push it to the panel. Start with a 10-minute interval in Lineups. Use the panel refresh button to test a manual update.

## Troubleshooting

- **Blank widget** — Test the URL from the Tesserae host. Use the LAN address, check VLAN rules, and ensure embedding is allowed. The Go page needs no JavaScript. A proxy can block framing.
- **401 or 403** — Check the key and base URL. For a redirect, enter the final service URL directly. For connection failures check DNS, port and TLS trust from the container.
- **Stale data** — The timestamp is the collection time. The server fetches on request, reusing each result for one minute. A browser reloads every ten minutes. The panel follows its own Tesserae schedule. A disconnected e-paper screen may keep its last frame.
- **Changing the design** — Edit dashboard.html and run `docker compose up -d --build`. Keep `grid-template-columns:minmax(0,1fr)` on `.list` and `min-width:0` on entries; without them, long nowrap titles expand the column and overlap the next one. Add a new collector alongside plexMovies() in main.go, markets() in market.go or services() in docker.go, and start it from collect(). Use main_test.go to simulate its response before connecting hardware.
- **Stop** — Run `docker compose down` in the project directory. Your .env stays on disk.
