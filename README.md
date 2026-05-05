# sourcemap-loader

Tiny Go HTTP service that accepts `.zip` archives of sourcemaps and extracts
them to `<downloads_root>/<project>/<version>`.

## Endpoints

- `GET /healthz` — liveness probe, returns `200 OK`. No auth.
- `POST /api/v1/sourcemaps` — upload archive. Auth via `X-Api-Token` header
  when `API_TOKEN` is configured.

### Upload request

`multipart/form-data` with fields:

| Field       | Type   | Description                                |
|-------------|--------|--------------------------------------------|
| `project`   | string | Project name (path-segment safe)           |
| `version`   | string | Release version (path-segment safe)        |
| `sourcemap` | file   | `.zip` archive containing sourcemap files  |

Names must match `^[A-Za-z0-9_][A-Za-z0-9._-]*$` (no path separators, no
leading dot).

### Response

`201 Created` with JSON body:

```json
{
  "status": "ok",
  "path": "./downloads/myproj/1.2.3",
  "files_extracted": 12
}
```

## Configuration

| Setting        | Env var           | Flag                | Default       |
|----------------|-------------------|---------------------|---------------|
| Listen port    | `PORT`            | `-port`             | `8080`        |
| Downloads root | `DOWNLOADS_ROOT`  | `-downloads-root`   | `./downloads` |
| API token      | `API_TOKEN`       | `-api-token`        | (unset)       |
| Max upload     | `MAX_UPLOAD_SIZE` | `-max-upload-size`  | `104857600`   |

Flags override env vars. `MAX_UPLOAD_SIZE` is the cap on the compressed
upload size in bytes.

If `API_TOKEN` is unset, all requests are allowed. If set, every request to
`/api/v1/*` must include `X-Api-Token: <token>`.

## Run

```sh
go run ./cmd/server -port 8080 -downloads-root ./downloads
```

```sh
docker run --rm -p 8080:8080 \
  -v $(pwd)/downloads:/data \
  -e API_TOKEN=secret \
  ghcr.io/<owner>/sourcemap-loader:latest
```

## Test

```sh
go test ./...
```

## Release

Update the `VERSION` file on `master`. The GitHub workflow will build and
push `ghcr.io/<owner>/<repo>:<version>` and `:latest`.
