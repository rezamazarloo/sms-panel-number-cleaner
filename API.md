# Number Cleaner API

For local development, call `http://127.0.0.1:8085` directly.

| Endpoint | Returns |
| --- | --- |
| `GET /health` | HTTP 200 with `{"status":"ok"}` |
| `POST /clean` | JSON counts, unique mobile and landline numbers, and invalid records |
| `POST /clean/txt` | Plain text download of all unique valid numbers |

## GET /health

No authentication or upload is required. The endpoint remains available
when the service is processing the maximum number of concurrent uploads.

```sh
curl -fsS http://127.0.0.1:8085/health
```

## Upload requests

Both POST endpoints require `Authorization: Bearer <access-token>` and
`multipart/form-data`. Use the user's 15-minute RS256 access token issued by
Django. Missing, invalid and expired tokens receive HTTP 401 before processing.
Send **1–10 non-empty files**, each up to **5 MiB (5,242,880 bytes)**.
Repeat the `file` field for each TXT, CSV, XLS or XLSX upload. Ten files of
5 MiB each are accepted together (50 MiB of file data). If you send more
than 10 files or any file is too large, the whole request fails with HTTP 413.

All files and worksheets are processed together, with valid numbers deduplicated
across the whole request.

With a current Django access token in `ACCESS_TOKEN`, run this from the host.
Change the path to `/clean/txt` to print just the numbers.

```sh
printf 'Authorization: Bearer %s\n' "$ACCESS_TOKEN" |
  curl -sS -H @- -F 'file=@contacts.txt' http://127.0.0.1:8085/clean
```

Example `contacts.txt`

```text
09373664099
+989373664099
02112345678
bad
```

## POST /clean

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
- `counts.unique` is the sum of unique mobiles and landlines.

For example, the line `09373664099 7` yields the mobile `09373664099`.
The extra digit also puts the entire line in `invalid`.

## POST /clean/txt

A successful response is a `text/plain; charset=utf-8` attachment named
`valid-numbers.txt`. Each line contains one unique 11-digit number. Mobiles
and landlines appear together in unspecified order. If no numbers are valid,
the service returns HTTP 200 with an empty body.

```text
09373664099
02112345678
```

The service streams the body without saving a TXT file. In a browser,
pass the selected files and access token to this function to receive a
[Blob](https://developer.mozilla.org/en-US/docs/Web/API/Response/blob).

```js
async function cleanAsText(files, accessToken) {
  const body = new FormData()
  for (const file of files) body.append("file", file)
  const response = await fetch("/clean/txt", {
    method: "POST",
    headers: { Authorization: `Bearer ${accessToken}` },
    body,
  })
  if (!response.ok) throw new Error(`Number cleaning failed (HTTP ${response.status})`)
  return response.blob()
}
```

## Errors

Both upload routes return service errors as JSON, for example `{"error":"valid bearer token required"}`.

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
