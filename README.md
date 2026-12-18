# SMS Panel Number Cleaner

A Go HTTP service for cleaning Iranian mobile and landline numbers from TXT,
CSV, XLS and XLSX uploads. Each request forms one batch. The service deduplicates
valid numbers across all files, worksheets and columns in that batch.

| Endpoint | Response |
| --- | --- |
| `GET /number-api/health` | HTTP 200 with `{"status":"ok"}` |
| `POST /number-api/clean` | JSON counts, unique `mobiles` and `phones`, and the original `invalid` records |
| `POST /number-api/clean/txt` | Plain text attachment with one unique valid mobile number per line |

Only the upload endpoints require authentication. Django must set the JWT
access token in the `sms_panel_access` HttpOnly cookie with a path that covers
`/number-api/`. See the [API guide](docs/API.md) for upload examples,
normalization rules, limits and error codes. See the
[development guide](docs/DEVELOPMENT.md) for the code layout, how to run tests
and what to check when changing the service.

## Start locally

Local Compose joins the infrastructure project's external Docker network,
`sms-panel`. Start the infrastructure project first so the network exists.
If it uses a different name, export `NUMBER_CLEANER_NETWORK` in the shell
that runs Compose. Other containers on the network can check the service
at `http://number-cleaner:8085/number-api/health`.

Save Django's **RSA public key** as `env/local/jwt-public.pem`, including
the PEM header and footer. Keep the private signing key in Django.

Local Compose requires `env/local/number-cleaner.env`. From the repository
root, copy the [template](env/local/number-cleaner.env.example) if the file
is missing. For an existing file, add `NUMBER_CLEANER_ALLOWED_ORIGINS=http://localhost:3000`
to allow uploads from the local frontend. Git ignores the local env file and public key.

```sh
cp -n env/local/number-cleaner.env.example env/local/number-cleaner.env
docker compose -f docker-compose.local.yml config --quiet
docker compose -f docker-compose.local.yml up -d --build --wait
docker compose -f docker-compose.local.yml ps
curl -fsS http://127.0.0.1:8085/number-api/health
```

[Local Compose](docker-compose.local.yml) publishes port `8085` on **all host
interfaces**. From another device on a trusted network, use
`http://<dev-host>:8085/number-api/health`. Host firewall rules still apply.

Compose mounts the public key read-only at `/env/local/jwt-public.pem`.
A missing, empty or invalid key prevents startup.
The service reads the key once. After replacing it, run
`docker compose -f docker-compose.local.yml up -d --force-recreate --wait`.

The health check calls `GET /number-api/health` without a token and expects HTTP 200.
It works even when all upload slots are busy. To stop the service, run
`docker compose -f docker-compose.local.yml down`.

## Deploy behind Nginx

[Production Compose](docker-compose.prod.yml) joins the infrastructure project's
external Docker network, `sms-panel`. It publishes no host ports. Nginx reaches
the service at `http://number-cleaner:8085` on that network.

### Prepare production files

Copy the [production template](env/prod/number-cleaner.env.example) and
review the limits in `env/prod/number-cleaner.env`. The following commands
validate the standalone production file without starting any containers.

```sh
cp -n env/prod/number-cleaner.env.example env/prod/number-cleaner.env
docker compose -f docker-compose.prod.yml config --quiet
```

### Start the service

Before deployment, save the **production Django RSA public key** at
`env/prod/jwt-public.pem`. The container user (UID 65532) needs read access.
Git ignores the env file and public key. Ensure the infrastructure network
exists. If its name differs from `sms-panel`, export `NUMBER_CLEANER_NETWORK`
in the shell that runs Compose.

Use the production file on its own. Combining it with the local file would
publish port `8085` on the host.

```sh
docker compose -f docker-compose.prod.yml up -d --build --wait
docker compose -f docker-compose.prod.yml ps
```

### Route requests through Nginx

Add this location to the infrastructure Nginx server on the same network.
Keep `proxy_pass` free of a trailing slash so Go receives the full
`/number-api/` path. With the example settings, allow 300 MiB of file data
plus 1 MiB for multipart headers and boundaries.

```nginx
location ^~ /number-api/ {
    client_max_body_size 301m;
    proxy_http_version 1.1;
    proxy_request_buffering off;
    proxy_buffering off;
    proxy_read_timeout 360s;
    proxy_pass http://number-cleaner:8085;
}
```

After reloading Nginx, check `GET /number-api/health` on the public HTTPS
origin. Expect HTTP 200 and `{"status":"ok"}`. When rotating the JWT public key,
recreate the cleaner with `docker compose -f docker-compose.prod.yml up -d --force-recreate --wait`.
Reload Nginx if the upstream container's IP changes.

## Configuration

The service reads its configuration at startup. Missing or blank required
settings prevent startup. Compose loads the file for the
selected environment, `env/local/number-cleaner.env` or `env/prod/number-cleaner.env`.

| Required variable | Local example | Purpose |
| --- | --- | --- |
| `NUMBER_CLEANER_JWT_PUBLIC_KEY_PATH` | `/env/local/jwt-public.pem` | Path to the RSA public key as seen by the running service. |
| `NUMBER_CLEANER_MAX_FILE_MB` | `30` | Maximum size of **each file** in MiB. Accepts 1–30. |
| `NUMBER_CLEANER_MAX_CONCURRENT` | `2` | Simultaneous requests, including upload and response time. Accepts 1–32. |

The optional `NUMBER_CLEANER_ALLOWED_ORIGINS` setting accepts a comma-separated
list of exact frontend origins, such as `http://localhost:3000,https://panel.example.com`.
Wildcards and paths are invalid. Leave it empty for same-origin deployments.
After editing the local env file, run `docker compose -f docker-compose.local.yml up -d --wait`
to apply the change. See [browser uploads](docs/API.md#cross-origin-browser-uploads).

The production key path inside the container is `/env/prod/jwt-public.pem`.
Both deployments mount only their own public key, read-only.

With the example settings, send **1–10 non-empty files, up to 30 MiB each**.
The server sets the request body limit to ten times the per-file limit plus
1 MiB for multipart headers and boundaries. If you change the per-file limit,
adjust Nginx’s `client_max_body_size` to match.

The [processing limits](docs/API.md#processing-limits) still apply, including
**256 MiB of decoded data per batch**. Exceeding an upload or processing
limit rejects the entire batch with HTTP 413.

## Memory and temporary storage

Both Compose files set a **256 MiB memory limit** and a **64 MiB reservation**.
The container runs as UID 65532 with a read-only root filesystem. Compose
mounts a separate disk-backed volume at `/tmp` in each environment
(`local-tmp` or `prod-tmp`). Linux can use available RAM to cache these files
and reclaim that memory as needed.

The cleaner stages uploads, deduplication shards and JSON results in this
volume. On Linux it unlinks each temporary file as soon as it opens it, so
the space is released when the file closes, even if the process exits.
The volume itself survives container recreation. Monitor free space on the
Docker host. Two concurrent batches can use 600 MiB for uploads alone,
plus space for shards and results.

## Request logs

To follow requests, run `docker compose -f docker-compose.local.yml logs -f`
or `docker compose -f docker-compose.prod.yml logs -f`. Each request
writes one line to stdout when the handler finishes. The service uses
`Asia/Tehran` for console logs, including when run outside Docker.

```text
time=2026-12-18T15:30:00.000+03:30 level=INFO msg=request method=POST path=/number-api/clean status=200 peer_ip=172.20.0.6 duration=2ms
```

- `peer_ip` identifies the direct connection to Go, which may be the Docker
  gateway or Nginx. The service ignores forwarded IP headers.
- `healthcheck=true` marks `GET /number-api/health` requests. To hide them, pipe the
  command through `grep -v 'healthcheck=true'`.
- `aborted=true` marks an interrupted request. The status shows the code
  already written, or `0` if no response had started.

Access logs omit query strings, cookies, authorization headers, upload
filenames, file contents and response bodies.
