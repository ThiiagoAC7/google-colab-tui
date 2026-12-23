# colab-tui

> [!NOTE] 
> Transparency: AI development tools were used in this repo. All outputs are reviewed.

`colab-tui` is a cross-platform terminal frontend for
[`google-colab-cli`](https://github.com/googlecolab/google-colab-cli). Use it to monitor active
Google Colab sessions, check compute unit balance, manage session lifecycle actions, and view VM
logs.

## Requirements

- Linux, macOS, or Windows
- Go 1.26.3 or newer
- `colab` (`google-colab-cli`) on `PATH` (tested with v0.8.x). `colab-cli` handles authentication.
- Optional: SSH key in `~/.ssh/` (only needed for `colab ssh` shell access and live log tailing)

## Build and install

Build and run from source:

```bash
go build ./cmd/colab-tui
./colab-tui
```

Or install with `go install`:

```bash
go install github.com/ThiiagoAC7/google-colab-tui/cmd/colab-tui@latest
```

## Keybindings

### Dashboard

| Key            | Action                                           |
| -------------- | ------------------------------------------------ |
| `j/k` or `↑/↓` | Move selection (mouse wheel and click also work) |
| `g/G`          | Jump to first or last session                    |
| `i`            | Toggle detail pane                               |
| `l`            | Open logs view (tracked sessions)                |
| `n`            | Create new session                               |
| `d/x`          | Stop tracked session (after confirmation)        |
| `s/Enter`      | Open `colab ssh` shell (tracked sessions)        |
| `o`            | Open connect URL in browser (not working)        |
| `c`            | Copy connect URL                                 |
| `r`            | Refresh now                                      |
| `a`            | Run `colab whoami` to sign in when signed out    |
| `?`            | Show help overlay                                |
| `q/Ctrl+C`     | Quit                                             |

### Logs view

| Key        | Action                                    |
| ---------- | ----------------------------------------- |
| `Tab`      | Switch between `History` and `Live Tail`  |
| `p`        | Edit remote log path (on `Live Tail` tab) |
| `r`        | Reload history or reconnect live tail     |
| `f`        | Toggle follow mode                        |
| `g/G`      | Jump to top or bottom                     |
| `Esc/l`    | Close logs and stop SSH tail              |
| `q/Ctrl+C` | Quit                                      |

## Viewing VM debug logs

The logs view has two tabs:

- History tab: Reads `~/.config/colab-cli/history/<session>.jsonl` read-only. Shows completed
  `colab exec` and `colab run` outputs (stdout, stderr, tracebacks, and plain display output). Uses
  zero SSH slots, but updates only after each execution finishes.
- Live Tail tab: Runs `colab ssh -s <session> -- tail -n 100 -F -- <path>`. Shows the last 100
  existing lines when you open it mid-run and streams new lines in real time. Closing the logs view
  stops the SSH process immediately to free the SSH slot.

The default remote log path is `/content/debug.log`. Press `p` on the `Live Tail` tab to change it
in-app.

### Tip: write progress logs to `/content/debug.log`

Python example (flushes each line immediately):

```python
with open("/content/debug.log", "a", buffering=1) as log:
    log.write("epoch 1 complete, loss=0.42\n")
    log.flush()
```

Shell example:

```bash
python train.py 2>&1 | tee -a /content/debug.log
```

One-line instruction you can give an AI agent:

> Write debug and progress logs to `/content/debug.log` and flush each write so I can tail them in
> `colab-tui`.

## Design choices and tradeoffs

- Wraps `colab-cli` instead of direct HTTP or the official `v1beta` REST API: `colab-cli` already
  handles cross-platform OAuth. This avoids Secret Service or D-Bus keyring code and avoids
  duplicating internal `/tun/m/` API logic. The official `colaboratory.googleapis.com/v1beta` API
  does not yet expose compute unit balance or hourly burn rate. Using it directly would also require
  users to manage their own Google Cloud project and OAuth client.
  - Possible future **TODO**: evaluate an optional direct `/tun/m/*` HTTP backend for faster polling,
    stopping orphan sessions, in-TUI account switching, at the cost of undocumented API drift, among
    other things.
- Strictly read-only local files: `colab-tui` never writes to `~/.config/colab-cli/sessions.json` or
  `history/.jsonl`, so only `colab-cli` changes local state. (Note: `colab sessions` itself updates
  `sessions.json` when called.)
- Accepted current limits:
  - `colab` takes about 0.6s to start per subprocess call. Background polling runs every 30s when
    sessions exist (60s when idle).
  - Orphan sessions (shown as `[?]`) are active Colab VMs missing from your local `sessions.json`
    (for example, started in the browser or on another machine). They cannot be stopped through
    `colab-cli` because `colab stop` requires a local session name.
    - Possible future **TODO**: a direct `/tun/m/*` HTTP backend could stop orphan sessions by endpoint
      ID.
  - Opening the session directly with `o` is not currently working. In tests, the `colab url`-format
    link doesnt attach to the existing vm.
    - **TODO**: solve this, or ditching opening in browser idea
  - No in-TUI account switching because `colab-cli` has no logout command. Press `a` only when
    signed out.
  - Live tailing uses one SSH session slot on the runtime and requires an SSH key accepted by Colab
    (`ed25519` or `ecdsa`).
  - **TODO**: related to the `o` problem. It is possible to create a vm on `colab.research.google.com`,
  then register it on `colab-cli` sessions, allowing it to pair them. A colab session can then be
  handled via CLI (e.g. an AI Agent) or manually via the browser. Dont know if the opposite is
  possible
