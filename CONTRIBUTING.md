# Building and changing Sept

You need Go 1.27+, [Bun](https://bun.sh) and the [Wails](https://v3.wails.io) command line
tool:

```bash
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
wails3 dev        # run with live reload
wails3 package    # build the app into bin/
wails3 task test  # check and test everything
```

Set `SEPT_DATA` to a different folder to run as several people on one machine. To work on
the interface alone, run `bun run dev` in `frontend` and open
<http://127.0.0.1:9245/?mock>.

[AGENTS.md](AGENTS.md) goes on from here: how the parts work together, what to keep in
mind, and how to test calls and several devices.

## Where everything is

| Folder | Contents |
|--------|----------|
| `cmd/node`, `internal/node` | the node |
| `internal/sfu` | call forwarding |
| `internal/app` | the app's logic, without any user interface |
| `internal/update`, `cmd/release` | updating the app, and signing what it updates to |
| `internal/store` | the history: signed entries, and what follows from them |
| `internal/invite`, `internal/identity` | keys and encryption |
| `frontend/src/lib/call.svelte.ts` | capturing, sending and receiving calls |
| `frontend/readme` | what makes the films and the pictures in the README and on the website |
| `guide` | the pages that the README links to |
| `docs` | the website at [sept.chat](https://sept.chat) |

## Releasing a version

Push a tag whose message says what's new. GitHub then builds a draft. The last command
signs and publishes it, on the Mac that has the keys, and apps update to it by themselves.
With a suffix, such as `v1.2.3-rc.1`, they don't.

```bash
git tag -a v1.2.3
git push origin v1.2.3
wails3 task publish TAG=v1.2.3
```

Anyone can check that a file was built here, with `gh attestation verify <file> --repo
piheta/sept`. For the Mac that is `sept-macos-unsigned.zip`, because the app is signed
after GitHub built it.
