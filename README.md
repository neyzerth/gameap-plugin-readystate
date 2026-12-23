# Ready State (GameAP plugin)

Tells whether a game server **finished loading** or is still booting, by
watching the log the server already writes. GameAP only knows "process
running" (`process_active`): the panel (and anything reading it, like the
Discord bot) says "online" the moment the process exists, but Minecraft,
Hytale and Sons of the Forest need seconds to a minute more before they
accept players. This plugin adds that missing intermediate state.

## States

| State | Meaning |
|---|---|
| `starting` | Process alive, game still booting |
| `ready` | The game's "loaded" marker of the current run was seen |
| `failed` | Process died while still loading |
| `stopped` | Process stopped after having been ready |
| `unknown` | The log could not be read — the plugin never guesses |

## How it works

- **Events** `SERVER_POST_START/RESTART` mark a run as `starting` from that
  moment; `SERVER_POST_STOP` closes it (`failed` if it never got ready,
  `stopped` otherwise). No user filter: a server started by another plugin
  or the daemon is loading all the same.
- **Scheduled task** (every 10 s by default): lists the servers the panel
  reports as running, reads the tail (last 1 MB) of each watched server's
  log through `gameap-nodefs` and folds the reading into the snapshot.
- **Markers** (verified against real logs):

  | Game | Log | Boot | Ready |
  |---|---|---|---|
  | Minecraft | `logs/latest.log` | `Starting minecraft server` | `Done (<n>s)! For help` |
  | Hytale | `logs/*_server.log` (newest) | `Booting up HytaleServer` | `Hytale Server Booted!` |
  | Sons of the Forest | `config/logs/sotf_log_*.txt` (newest) | — | `Dedicated server loaded.` |

  A run is only "ready" when its ready marker follows its own boot marker
  in the tail, and the file is not older than the run's start. A dated log
  that changes name, or a fixed log that shrinks (Minecraft truncates
  `latest.log` on start), means a new run. Once `ready`, the state sticks
  even when the markers scroll out of the tail window.

## HTTP route

`GET /api/plugins/readystate/state` (`RequiresAuth`, no admin — the Discord
bot's PAT can read it), same posture as the autostop plugin's `/notices`:

```json
{
  "servers": {
    "9": {
      "state": "starting",
      "since": 1766443200,
      "ready_at": 0,
      "updated_at": 1766443210
    }
  }
}
```

Times are Unix seconds. The snapshot lives in `gameap-storage` (key
`state`); when storage is momentarily unavailable the route answers 200
with an empty snapshot instead of failing.

## Panel UI

A block in the server page's Control tab (`server-control-blocks` slot,
between the status card and the console): amber "Cargando…", green "Listo"
(with load time), red "Falló al cargar". It polls the route above every 5 s
and renders nothing when the server has no entry. The block text is Spanish
for now — panel locales are out of scope for this plugin.

## Discord bot

The bot in `neyzerth/gameap-discord` reads this snapshot on demand in
`/status` and `/servers` and refines the plain process state (amber
"loading", red "failed to load"). Without the plugin installed the read
fails silently and the commands behave exactly as before.

## Permissions

`files`, `manage_servers` and `listen_events`. The panel derives used
permissions from the wasm import section, and the SDK's `gameap-nodefs` /
`gameap-servers` interfaces link their write calls too, so a log-reading
plugin must declare the broad grants even though it only calls
ReadDir/GetFileInfo/Download and `find_servers` — it never writes to any
game's files and never saves or deletes a server.

## Build

```bash
make deps      # clone GameAP v4.5.11 into .deps/gameap (the SDK is not published)
make test      # pure logic tests on the host toolchain
make build     # frontend + wasm into dist/readystate.wasm
make inspect   # list the wasm host imports/exports
```

Deploy: upload `dist/readystate.wasm` in Panel → Plugins; the manifest
declares `files`, `manage_servers` and `listen_events`, so installing
grants them all and no undeclared-capability warning appears.
