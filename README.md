# Random Item From Discogs

A tiny web app for picking a random item from a Discogs collection. It exposes
a query-driven JSON API (so it can be polled by other things, e.g. a TRMNL
display) plus a minimal HTML frontend for picking filters by hand.

## Configuration

Requires an env file (or real env vars) with:

    DISCOGS_TOKEN=<YOUR TOKEN>

Optional env vars:

    PORT       # port to listen on (default 8080)
    CACHE_DIR  # where to store the collection cache (default ~/.cache/random-discogs-item)
    DEBUG      # set to "true" for verbose logging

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
