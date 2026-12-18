# Number Cleaner API

All routes start with `/number-api/`. Use `http://127.0.0.1:8085` on the
development host or `http://<dev-host>:8085` from another device. In production,
use the same paths on the panel's HTTPS origin through Nginx. Requests to
the old unprefixed paths return HTTP 404.

| Endpoint | Returns |
| --- | --- |
| `GET /number-api/health` | HTTP 200 with `{"status":"ok"}` |
| `POST /number-api/clean` | JSON counts, unique mobile and landline numbers, and invalid records |
| `POST /number-api/clean/txt` | Plain text download of unique valid mobile numbers only |

## GET /number-api/health

No authentication or upload is required. The endpoint remains available
when the service is processing the maximum number of concurrent uploads.

```sh
curl -fsS http://127.0.0.1:8085/number-api/health
```

## Authentication

Both upload endpoints read the raw JWT from the `sms_panel_access` cookie.
The cleaner ignores the `Authorization` header and rejects duplicate
`sms_panel_access` cookies.

Django must set the cookie with `HttpOnly` and a path that covers
`/number-api/` (for example, `Path=/`). Use `Secure` in production.
The browser sends the cookie automatically on same-origin requests.

Django issues 15-minute RS256 access tokens. The cleaner accepts RS256 only, verifies
the signature, requires an unexpired `exp` and honors `nbf` when present.
If Django supplies [Simple JWT's token_type claim](https://django-rest-framework-simplejwt.readthedocs.io/en/latest/settings.html#token-type-claim),
its value must be `access`. Refresh tokens marked `refresh` are rejected.

The check is stateless. The cleaner uses the signed expiration time and does
not query revocation lists, check user status or issue new tokens. It does
not require a particular issuer or audience. Send tokens over HTTPS and keep
them out of URLs and logs.

## Cross-origin browser uploads

Set `NUMBER_CLEANER_ALLOWED_ORIGINS` to a comma-separated list of trusted
frontend origins. The local template shows two ports.

```env
NUMBER_CLEANER_ALLOWED_ORIGINS=http://localhost:3000,http://localhost:3001
```

Keep only the origins you use. Send uploads to `http://localhost:8085` with
`credentials: "include"`. Use `localhost` consistently for login and uploads
so the browser can send the `sms_panel_access` cookie.

Both upload routes answer an allowed `OPTIONS` preflight with HTTP 204
without a cookie. They allow `POST` and the headers requested in
`Access-Control-Request-Headers`. The browser can read the upload response
even on errors such as HTTP 401 and 429. For HTTP 429, read the delay in
seconds with `response.headers.get("Retry-After")`.

## Upload requests

Both POST endpoints reject missing, invalid or expired tokens with HTTP 401
before processing the request. Use `multipart/form-data` and repeat the `file`
field for each TXT, CSV, XLS or XLSX upload.

Send **1–10 non-empty files**. Both example configurations allow **30 MiB
(31,457,280 bytes) per file**, or 300 MiB of file data across ten files.
The request body limit includes an additional 1 MiB for multipart headers
and boundaries. Deployments can lower the per-file limit.

The [processing limits](#processing-limits) apply separately. For example,
a batch that fits the upload limit can still exceed **256 MiB of decoded
data**. Exceeding either limit rejects the whole request with HTTP 413.

All files and worksheets are processed together, with valid numbers deduplicated
across the whole request. If the upload is interrupted, the service discards the
entire batch. Retry with all files. A truncated multipart body returns HTTP 400
if the connection still allows a response.

With a current Django access token in `ACCESS_TOKEN`, run this from the host.
Change the path to `/number-api/clean/txt` to print only the unique valid mobile numbers.

```sh
printf 'Cookie: sms_panel_access=%s\n' "$ACCESS_TOKEN" |
  curl -sS -H @- -F 'file=@contacts.txt' http://127.0.0.1:8085/number-api/clean
```

Example `contacts.txt`

```text
09373664099
+989373664099
02112345678
bad
```

## POST /number-api/clean

```json
{
  "counts": {
    "records": 4,
    "invalid": 1,
    "valid": 3,
    "duplicates": 1,
    "unique": 2,
    "mobiles": 1,
    "phones": 1
  },
  "mobiles": ["09373664099"],
  "phones": ["02112345678"],
  "invalid": ["bad"]
}
```

`mobiles` and `phones` contain unique 11-digit strings in unspecified order.
`invalid` contains one string per invalid record in input order, including
repeated values, headers and blank TXT lines. It is `[]` when every record is
valid. Excel values use the stored cell text. Invalid UTF-8 bytes become
the Unicode replacement character (`�`).

- `counts.records` counts TXT lines and non-empty table cells.
- `counts.invalid` is the length of `invalid`. It includes records with no
  match, invalid text or unmatched digits.
- `counts.valid` counts extracted numbers, including duplicates. One record
  can contain multiple numbers.
- `counts.duplicates` is `counts.valid` minus `counts.unique`.
- `counts.mobiles` and `counts.phones` are the lengths of the corresponding arrays.
- `counts.unique` is the sum of those two lengths.

For example, the line `09373664099 7` yields the mobile `09373664099`.
The extra digit also puts the entire line in `invalid`.

## POST /number-api/clean/txt

A successful response is a `text/plain; charset=utf-8` attachment named
`valid-numbers.txt`. It contains the same unique valid numbers as the JSON
`mobiles` array, one 11-digit number starting with `09` per line, in unspecified
order. Landlines are excluded. If the upload contains no valid mobile numbers,
the service returns HTTP 200 with an empty body.

```text
09373664099
```

The service streams the body without saving a TXT file. In a browser,
pass the selected files to this function to receive a
[Blob](https://developer.mozilla.org/en-US/docs/Web/API/Response/blob).
Use `cleanAsText(files, "http://localhost:8085")` for local development
or `cleanAsText(files)` on the same origin.

```js
async function cleanAsText(files, apiOrigin = "") {
  const body = new FormData()
  for (const file of files) body.append("file", file)
  const response = await fetch(`${apiOrigin}/number-api/clean/txt`, {
    method: "POST",
    credentials: "include",
    body,
  })
  if (!response.ok) throw new Error(`Number cleaning failed (HTTP ${response.status})`)
  return response.blob()
}
```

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
The text download includes only unique valid mobile numbers.

## Processing limits

- Each batch allows 10 million records, 10 million extracted numbers, 256 MiB
  of decoded data and 64 million worksheet positions including gaps.
- A TXT line, CSV record or cell can be up to 256 KiB. Each workbook can
  contain up to 256 sheets. XLSX archives allow 4,096 entries and 128 MiB
  expanded in total, with a 32 MiB limit per entry outside the worksheets directory.
- The server allows two minutes to read the request and five minutes for
  upload and processing together. The HTTP write deadline is six minutes.
- When all processing slots are busy, the service returns HTTP 429. Respect
  `Retry-After` and rewind the file streams before retrying.

## Errors

Both upload routes return service errors as JSON, for example
`{"error":"valid access token required"}`.

| Status | Meaning |
| --- | --- |
| 400 | Missing, empty or malformed upload |
| 401 | Missing, invalid or expired access token |
| 408 | Processing timed out |
| 413 | Upload or processing limit exceeded |
| 415 | Unsupported content type or file extension |
| 422 | Malformed CSV or unsupported workbook |
| 429 | Service busy. Retry after the delay in `Retry-After`. |
| 500 | Internal processing error |
