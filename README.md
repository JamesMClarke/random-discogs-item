# Random Item From Discogs

A tiny web app for picking a random item from a Discogs collection. It exposes
a query-driven JSON API (so it can be polled by other things, e.g. a TRMNL
display) plus a minimal HTML frontend for picking filters by hand.

## Configuration

Requires an env file (or real env vars) with:

    DISCOGS_TOKEN=<YOUR TOKEN>

Optional env vars:

    PORT               # port to listen on (default 8080)
    CACHE_DIR          # where to store the collection cache (default ~/.cache/random-discogs-item)
    DEBUG              # set to "true" for verbose logging
    TRMNL_WEBHOOK_URL  # if set, pushes a random item to this TRMNL webhook plugin URL on a timer
    TRMNL_INTERVAL     # how often to push to TRMNL, as a Go duration (default 15m)

## Running locally

    make run
    # or: make runDebug

Then visit http://localhost:8080/ for the form, or call the API directly:

    curl "http://localhost:8080/api/random?who=james&singles=true&not-shared=true"

### API

`GET /api/random`

Query params (all optional):

| param         | values                    | default |
|---------------|---------------------------|---------|
| `who`         | `alice`, `james`, `both`  | `both`  |
| `singles`     | `true`, `false`           | `false` |
| `not-shared`  | `true`, `false`           | `false` |
| `force-update`| `true`, `false`           | `false` |

Returns JSON:

```json
{
  "title": "...",
  "artists": ["..."],
  "year": 2020,
  "cover_image": "https://...",
  "thumb": "https://...",
  "folder": "James LPs"
}
```

`GET /healthz` returns `200 ok` for container health checks.

### Pushing to a TRMNL device

Set `TRMNL_WEBHOOK_URL` to your TRMNL private plugin's webhook URL (found on
the plugin's settings page — looks like
`https://usetrmnl.com/api/custom_plugins/<uuid>`) and the app will pick a new
random item (using the `both`/no-singles/shared-included filters) and POST it
there every 15 minutes, as:

```json
{"merge_variables": {"title": "...", "artists": ["..."], ...}}
```

Use that data in your TRMNL plugin's template (Liquid). Adjust the interval
with `TRMNL_INTERVAL` (a Go duration, e.g. `30m`) — note TRMNL rate-limits
webhook plugins to 12 requests/hour on free accounts (30/hour on TRMNL+), so
don't go below `5m`.

## Running in a container

The image is built as a static binary on top of `distroless/static`, so it's
small and has no shell.

### docker compose (recommended)

    make up      # docker compose up --build
    make down    # docker compose down

This reads `.env` for `DISCOGS_TOKEN`, publishes port 8080, persists the
collection cache in a named volume (`cache:/data`, via `CACHE_DIR=/data`), and
wires up a healthcheck. Since distroless has no shell/curl, the container
image doubles as its own healthcheck probe: `/random-discogs-item
-healthcheck` hits `/healthz` internally and exits 0/1.

### Plain docker

    make docker-build
    make docker-run

Or manually, pointing at your own env:

    docker build -t random-discogs-item .
    docker run --rm -p 8080:8080 -e DISCOGS_TOKEN=<your token> random-discogs-item

The container is built for `linux/amd64` regardless of the host architecture
(cross-compiled via `GOOS`/`GOARCH`, no QEMU needed for the Go build itself).

By default the collection cache is written under the container's home
directory, which only persists for the life of the container. To persist it
across restarts, mount a volume and point `CACHE_DIR` at it:

    docker run --rm -p 8080:8080 -e DISCOGS_TOKEN=<your token> \
      -e CACHE_DIR=/data -v rdi-cache:/data random-discogs-item
