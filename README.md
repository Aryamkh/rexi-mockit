# rexi-mockit

A config-driven HTTP echo and mock server written in Go. It is a fork and Go rewrite of
[mendhak/docker-http-https-echo](https://github.com/mendhak/docker-http-https-echo): requests are
still echoed as JSON, and a `config.json` now decides how selected requests are mocked.

**Public image:** `ghcr.io/aryamkh/rexi-mockit:v1`

## Quick start

~~~bash
docker pull ghcr.io/aryamkh/rexi-mockit:v1
docker run --rm -p 8080:8080 ghcr.io/aryamkh/rexi-mockit:v1
~~~

To use a different configuration, mount it over `/app/config.json`:

~~~bash
docker run --rm -p 8080:8080 \
  -v "$PWD/config.json:/app/config.json:ro" \
  ghcr.io/aryamkh/rexi-mockit:v1
~~~

Or run the local build with Docker Compose:

~~~bash
docker compose up --build
~~~

## Try the bundled config

The repository's `config.json` is copied into the image and loaded on startup.

~~~bash
# No rule matches: 200 and the usual request echo as JSON
curl -i http://localhost:8080/anything

# X_headers_example equals miow: 403 and a custom response body
curl -i -H 'X_headers_example: miow' http://localhost:8080/anything

# /api/v1/test: 500, response body Miow, and "Miow" is written to stdout
curl -i http://localhost:8080/api/v1/test
docker logs <container-name>
~~~

Expected defaults from `config.json`:

| Request condition | Status | Response body | Stdout log |
| --- | ---: | --- | --- |
| `X_headers_example: miow` (any path) | 403 | `sum custom log as a response text` | `sum custom log as a response text` |
| path `/api/v1/test` | 500 | `Miow` | `Miow` |
| Anything else | 200 | JSON request echo | Request log |

Rules are evaluated in order; the first matching rule wins. The header rule is listed before the
path rule, so a request to `/api/v1/test` that also has `X_headers_example: miow` receives 403.

## Configuration

`config.json` is read once at startup. Restart the container after changing it.

| Field | Default | Description |
| --- | --- | --- |
| `listen` | `:8080` | Address passed to the HTTP listener. |
| `default_status` | `200` | Status for requests that match no rule. |
| `default_headers` | none | Headers added to every response. |
| `log_requests` | `true` | Write a JSON access log line for every request. Rule logs are always written. |
| `rules` | `[]` | Ordered list of mock rules. |

Each rule has the shape below. A rule matches only when **all** conditions in `match` match.

~~~json
{
  "name": "route-api-v1-test",
  "match": {
    "path": "/api/v1/test",
    "method": "GET",
    "headers": { "X_headers_example": "miow" },
    "query": { "mode": "strict" }
  },
  "response": {
    "status": 500,
    "body": "Miow",
    "headers": { "Content-Type": "text/plain; charset=utf-8" }
  },
  "log": "Miow"
}
~~~

- `match.path` is an exact URL path. `match.method` is optional. Header names are matched
  case-insensitively and header values exactly; a comma-separated header with multiple values matches
  if any value equals the configured value. Query parameters match exactly.
- `response.status` defaults to `default_status`. `response.body` is sent as a plain-text body when no
  `Content-Type` is configured. Omit `body` for an empty response, or set `"echo": true` to return the
  request echo JSON with the rule's status and headers. `echo` and `body` cannot be combined.
- `log` is optional. When the rule matches, the value is emitted as the message (the `msg` field) of a
  JSON log line on stdout, in addition to the request log line.
- Unmatched requests return an echo containing `method`, `path`, `url`, `headers`, `query`, `body`,
  `json` (when the request is JSON), `cookies`, `host`, `hostname`, `httpVersion`, `protocol`,
  `remoteAddr`, `xhr`, and `os.hostname`.
- The request body is capped at 1 MiB. Unknown config fields are rejected at startup.

A minimal custom configuration:

~~~json
{
  "listen": ":8080",
  "default_status": 200,
  "rules": [
    {
      "match": { "headers": { "X_headers_example": "miow" } },
      "response": { "status": 403, "body": "sum custom log as a response text" },
      "log": "sum custom log as a response text"
    }
  ]
}
~~~

## Logging

Logs are JSON lines written to stdout (structured through Go's `log/slog`). The matched rule's log
message is the line's `msg` value, so the bundled config prints `Miow` for `/api/v1/test`:

~~~json
{"time":"...","level":"INFO","msg":"Miow","method":"GET","path":"/api/v1/test","status":500,"rule":"route-api-v1-test","custom_log":"Miow"}
~~~

Set `"log_requests": false` to suppress the access log line; rule log lines still print.

## Environment variables

| Variable | Description |
| --- | --- |
| `CONFIG_FILE` | Path to the config file. Defaults to `config.json`; the image sets `/app/config.json`. |
| `PORT` | If set, overrides the port from `listen` while keeping its host. |

The `-config` flag and `-version` flag are also available: `./rexi-mockit -config ./config.json`.

## Build and test

Requires Go 1.23 or newer.

~~~bash
go test ./...
go vet ./...
go run . -config config.json
docker build -t rexi-mockit:v1 .
bash scripts/smoke-test.sh rexi-mockit:v1
~~~

The Dockerfile uses a multi-stage build, a static Go binary, Alpine, and a non-root user. The
container exposes TCP 8080.

## CI/CD and GHCR

[.github/workflows/ci-cd.yml](.github/workflows/ci-cd.yml) runs tests and vet on pushes and pull
requests. On a push to `main` (or a manual workflow dispatch) it:

1. builds a multi-architecture image (`linux/amd64` and `linux/arm64`),
2. pushes these tags to GitHub Container Registry:
   `ghcr.io/aryamkh/rexi-mockit:v1`, `latest`, and `sha-<commit>`,
3. smoke-tests the published image.

The workflow uses the built-in `GITHUB_TOKEN` with `packages: write`. The package is exposed publicly
at
[ghcr.io/aryamkh/rexi-mockit](https://github.com/Aryamkh/rexi-mockit/pkgs/container/rexi-mockit).
To pull without credentials: `docker pull ghcr.io/aryamkh/rexi-mockit:v1`.

## Relationship to the upstream project

This is a Go rewrite of the core echo idea from
[mendhak/docker-http-https-echo](https://github.com/mendhak/docker-http-https-echo), with the
config-driven rule engine added. The upstream MIT license is retained in [LICENSE.md](LICENSE.md).
The Node.js version's broader option matrix (for example HTTP/2, TLS certificates, mTLS, JWT
decoding, Prometheus metrics, and environment-variable echoing) is not part of this Go rewrite.
