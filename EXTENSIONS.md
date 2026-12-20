# VivaPad External Extensions (NDJSON Protocol v1)

VivaPad supports lightweight out-of-process extensions. Each extension is a
folder containing a `manifest.json` and a self-contained executable or script.
The host talks to the process over standard input/output using one JSON object
per line (NDJSON). No network service or SDK is required.

## Folder layout

```
<config-dir>/extensions/<extension-id>/
  manifest.json
  bin/tool            # executable inside the extension directory
```

The runtime executable path in `manifest.json` must be relative and stay inside
the extension folder. Symlinks that escape the folder are rejected. The host
hashes both the manifest and the executable; saved permission grants are tied
to those hashes.

## Manifest

```json
{
  "schema": 1,
  "id": "com.example.upper",
  "name": "Uppercase Demo",
  "version": "1.0.0",
  "description": "Converts the selection or document to uppercase.",
  "runtime": {
    "command": ["./bin/run.sh"],
    "windows": ["./bin/run.cmd"],
    "env": {}
  },
  "commands": [
    {
      "id": "upper",
      "title": { "en": "Uppercase", "zh-CN": "转为大写" },
      "input": "selection_or_document",
      "output": "replace_input",
      "permissions": ["read_selection", "read_document", "write_selection", "write_document"],
      "timeout_ms": 5000
    }
  ]
}
```

Limits: `manifest.json` up to 64 KiB, 1–64 commands per extension. `runtime.command`
may point to a platform script/binary inside the extension directory;
`runtime.windows` optionally overrides the command on Windows. `runtime.env`
adds environment variables on top of a small whitelist (`PATH`, `HOME`,
`USERPROFILE`, `TEMP`, `TMP`, `LANG`, `SystemRoot`).

## Permissions

Permissions are declared per command and shown in a consent prompt before the
first run. Users can allow once, allow always, or deny; **Always Allow** grants
are persisted and can be reset from the Extensions manager.

| Permission | Grants |
| --- | --- |
| `read_selection` | Receive the current selection text. |
| `read_document` | Receive the full document text (or empty selection fallback). |
| `write_selection` | Replace the selection with returned text/edits. |
| `write_document` | Replace the document with returned text/edits. |
| `read_path` | Receive the document's file path in `context.path`. |
| `network` | High risk: extension may access the network itself. |
| `run_process` | High risk: extension may spawn child processes. |
| `read_files` | High risk: extension may read other files. |

VivaPad enforces document-data permissions at the protocol layer. It does not
sandbox the operating system: an executable can still perform whatever OS
actions its user account allows. High-risk permissions are marked in the
consent dialog.

## Invocation protocol

The host starts the process and writes exactly one request line to stdin:

```json
{
  "v": 1,
  "type": "invoke",
  "id": "call-42",
  "command": "upper",
  "context": {
    "app_version": "v1.2.0",
    "platform": "darwin",
    "language": ".txt",
    "eol": "lf",
    "encoding": "utf-8",
    "path": "/tmp/demo.txt"
  },
  "input": {
    "kind": "selection",
    "text": "hello",
    "start": 0,
    "end": 5
  }
}
```

- `input.kind` is `selection`, `document`, or `none` depending on command
  `input` and the permissions granted. `input.text` is UTF-8 with the document's
  line ending (`eol`: `lf`, `crlf`, or `cr`).
- `input.start` / `input.end` are byte offsets into `input.text` (the range that
  will be replaced when edits are returned).
- The process must write one JSON line to stdout and exit:

```json
{
  "v": 1,
  "type": "result",
  "id": "call-42",
  "status": "ok",
  "replace_all": "HELLO",
  "message": "Converted to uppercase"
}
```

Response fields:

- `status`: `ok`, `noop`, or `error`. For `error`, `message` is shown to the user.
- `replace_all` (optional string): replaces the whole `input.text` range.
- `edits` (optional array of `{start,end,text}`): byte offsets relative to
  `input.text`, sorted and non-overlapping, on UTF-8 rune boundaries. Replacement
  text is normalized to the document's EOL.
- `message` (optional string): sanitized status/toast text (up to 240 runes).
- `decorations` (optional array): `{line, badge, color, hover}` 1-based gutter
  markers attached to the target document until it is closed.
- `panel` (optional object): `{id, title, kind: "text"|"table", content,
  columns, rows}` opens a scratch result tab.

The `id` in the response must match the request `id` if both are non-empty.
Stale results are rejected if the target document changed while the process ran.

### Limits and safety

- Input: 16 MiB; output: 32 MiB; stderr tail: 8 KiB.
- Timeout: 5 seconds by default, configurable up to 60 seconds via `timeout_ms`.
- Up to 4 concurrent extension processes.
- Each run requires an explicit permission grant (once or persisted).
- Extensions are unavailable for large paged documents and lightweight views.

## Minimal example (POSIX shell)

`manifest.json`:

```json
{
  "schema": 1,
  "id": "com.example.upper",
  "name": "Uppercase Demo",
  "version": "1.0.0",
  "runtime": { "command": ["./bin/run.sh"] },
  "commands": [
    {
      "id": "upper",
      "title": "Uppercase",
      "input": "selection_or_document",
      "output": "replace_input",
      "permissions": ["read_selection", "read_document", "write_selection", "write_document"]
    }
  ]
}
```

`bin/run.sh` (make it executable with `chmod +x`):

```sh
#!/bin/sh
read -r line
text=$(printf '%s' "$line" | sed -n 's/.*"text":"\([^"]*\)".*/\1/p')
upper=$(printf '%s' "$text" | tr '[:lower:]' '[:upper:]')
printf '{"v":1,"type":"result","status":"ok","replace_all":"%s","message":"Converted"}\n' "$upper"
```

For real extensions, parse the request with a JSON library in your language of
choice (Python, Node.js, Go, Rust, etc.) and print exactly one JSON result line.
On Windows, provide `runtime.windows` pointing to a `.cmd`, `.ps1` launcher, or
an executable that follows the same stdin/stdout contract.

## Managing extensions

Open **Extensions** from the command palette or the Extensions & Ecosystem menu
to discover, import, remove, and run extensions, reset permission grants, or
install the built-in sample pack (SQL format, cron explain, cURL format).
