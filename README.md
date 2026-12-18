# SMS Panel Number Cleaner

A Go HTTP service for cleaning Iranian mobile and landline numbers from TXT,
CSV, XLS and XLSX uploads. Each request forms one batch. The service deduplicates
valid numbers across all files, worksheets and columns in that batch.

| Endpoint | Response |
| --- | --- |
| `GET /health` | HTTP 200 with `{"status":"ok"}` |
| `POST /clean` | JSON counts, unique `mobiles` and `phones`, and the original `invalid` records |
| `POST /clean/txt` | Plain text attachment with one unique valid number per line |

Only the upload endpoints require a Django-issued JWT access token. See the [API guide](API.md)
for multipart uploads, a browser Blob example, count definitions and error codes.

## Start locally

Save Django's **RSA public key** as `env/local/jwt-public.pem`, including
the PEM header and footer. Git ignores this local file. Keep the private
signing key in Django. The cleaner verifies signatures locally.

Run these commands from the repository root.

```sh
docker compose -f docker-compose.local.yml config --quiet
docker compose -f docker-compose.local.yml up -d --build --wait
docker compose -f docker-compose.local.yml ps
curl -fsS http://127.0.0.1:8085/health
```

[Local Compose](docker-compose.local.yml) publishes the service at
`http://127.0.0.1:8085` and mounts the public key read-only at
`/env/local/jwt-public.pem`. A missing, empty or invalid key prevents startup.
The service reads the key once. After replacing it, run
`docker compose -f docker-compose.local.yml up -d --force-recreate --wait`.

The health check calls `GET /health` without a token and expects HTTP 200.
It works even when all upload slots are busy. To stop the service, run
`docker compose -f docker-compose.local.yml down`.

## Authentication

Send `Authorization: Bearer <access-token>` on each upload. Django issues
15-minute RS256 access tokens. The cleaner accepts RS256 only, verifies
the signature, requires an unexpired `exp` and honors `nbf` when present.
If Django supplies [Simple JWT's token_type claim](https://django-rest-framework-simplejwt.readthedocs.io/en/latest/settings.html#token-type-claim),
its value must be `access`. Refresh tokens marked `refresh` are rejected.

The check is stateless. The cleaner uses the signed expiration time and does
not query revocation lists, check user status or issue new tokens. It does
not require a particular issuer or audience. Send tokens over HTTPS and keep
them out of URLs and logs.

## Local configuration

Compose uses the defaults below unless you override them in the
Git-ignored `env/local/number-cleaner.env` using the
[environment template](env/local/number-cleaner.env.example).

| Variable | Default | Purpose |
| --- | --- | --- |
| `NUMBER_CLEANER_MAX_FILE_MB` | `5` | Maximum size of **each file** in MiB. Accepts 1–5. |
| `NUMBER_CLEANER_MAX_CONCURRENT` | `2` | Simultaneous requests, including upload and response time. Accepts 1–32. |

A request accepts **1–10 non-empty files, up to 5 MiB each** by default.
Ten full-size files total 50 MiB. The server allows an additional 1 MiB for
multipart headers and boundaries. An eleventh file or any oversized file
causes the entire batch to fail with HTTP 413.

## Request logs

Run `docker logs -f sms-panel-number-cleaner` to follow requests. Each request
writes one line to stdout when the handler finishes.

```text
time=2026-12-18T12:00:00.000Z level=INFO msg=request method=POST path=/clean status=200 peer_ip=172.20.0.6 duration=2ms
```

- `peer_ip` identifies the direct connection to Go, which may be the Docker
  gateway. The service ignores forwarded IP headers.
- `healthcheck=true` marks `GET /health` requests. To hide them, pipe the
  command through `grep -v 'healthcheck=true'`.
- `aborted=true` marks an interrupted request. The status shows the code
  already written, or `0` if no response had started.

Access logs omit query strings, authorization headers, upload filenames,
file contents and response bodies.

## Input and normalization

- **TXT and CSV** use UTF-8 with an optional BOM. CSV supports commas,
  semicolons, tabs and quoted fields. Each TXT line or non-empty table cell
  is a record. Text headers count as invalid records.
- **Excel** supports unencrypted XLS (Excel 97–2003 BIFF8) and XLSX workbooks.
  The reader uses stored cell values and cached formula results. Store phone
  numbers as text to preserve leading zeros.
- **Digits and prefixes** can use ASCII, Persian or Arabic-Indic digits.
  Spaces and punctuation between digits are allowed. The parser accepts ten
  national digits starting with 1–9, optionally prefixed by `0`, `98`, `+98`
  or `0098`. For example, `۰۹۳۷۳۶۶۴۰۹۹` and `+98 937 366 4099` both become
  `09373664099`.
- **Results** use 11 ASCII digits with a leading zero. Numbers starting with
  `09` go into `mobiles` and other accepted numbers go into `phones`. The order
  of valid numbers is unspecified. Validation checks the number's format
  only. It cannot establish whether a number is assigned or reachable.

One record can contain several numbers. The parser rejects records containing
letters or invalid UTF-8. If it recovers a number from a numeric record with
leftover digits, the number appears in the valid results and the whole record
also appears in the `invalid` array. The array preserves input order and repeats.
The text download includes only valid numbers.

## Processing and limits

Each request gets a private temporary directory. The service receives the
whole batch before processing it, streams rows, and partitions normalized
numbers into small buffers that spill to disk. It deduplicates one partition
at a time. `/clean` writes valid numbers and invalid records to temporary
lists before streaming JSON. `/clean/txt` streams numbers as it deduplicates
them. It never creates a TXT result file or a download URL.

Allow disk space for uploads, intermediate data and results in the container's
writable layer. Excel metadata and shared strings also require memory.
Temporary files are removed on completion, errors and cancellation. Forced
termination can leave files in the container until it is removed.

- Each batch allows 10 million records, 10 million extracted numbers, 256 MiB
  of decoded data and 64 million worksheet positions including gaps.
- A TXT line, CSV record or cell can be up to 256 KiB. Each workbook can
  contain up to 256 sheets. XLSX archives allow 4,096 entries and 128 MiB
  expanded in total, with a 32 MiB limit per entry outside the worksheets directory.
- The server allows two minutes to read the request and five minutes for
  upload and processing together. The HTTP write deadline is six minutes.
- When all processing slots are busy, the service returns HTTP 429. Respect
  `Retry-After` and rewind the file streams before retrying.

## Development

- [cmd/number-cleaner](cmd/number-cleaner) starts the server and runs the health check.
- [internal/config](internal/config) reads the local key and environment settings.
- [internal/server](internal/server) handles HTTP, authentication, logging and uploads.
- [internal/cleaner](internal/cleaner) reads files, normalizes numbers and writes results.
- [tests](tests) contains the tests and their sample workbooks.

To run without Docker, set any environment overrides in your shell and run
`go run ./cmd/number-cleaner` from the repository root. The key path is the
same as for Compose.

Run these checks with Go 1.27 and a C compiler for the race detector.
The tests generate temporary RSA keys and leave the local key untouched.

```sh
go test -race ./...
go vet ./...
docker compose -f docker-compose.local.yml config --quiet
```

The synthetic [XLS](tests/testdata/contacts.xls) and [XLSX](tests/testdata/contacts.xlsx)
fixtures contain the same two worksheets. The tests use them to verify that
the two readers produce equivalent results.
