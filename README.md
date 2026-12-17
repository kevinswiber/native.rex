# native.rex

A small compiled helper for [clutch.rex](https://github.com/kevinswiber/clutch.rex), the
plugin manager for Rex. It is optional. clutch.rex works without it.

Rex's Lua can open files and start programs, and nothing else. So clutch.rex starts `find`,
`mkdir`, `shasum`, `flock` or a `cmd` line whenever it needs anything more. The helper answers
those questions from the operating system instead, over a pipe, from one process. It also
gives clutch.rex what shell tools can't: a move that is one atomic step and never replaces
anything.

## Install

You need Go 1.25 or newer where Rex runs. Add the helper to your clutch.rex spec and turn it on:

```lua
require("clutch").setup({
  native = true,
  spec = {
    { "kevinswiber/native.rex", build = "go run ./cmd/install", lazy = true },
    -- your plugins
  },
})
```

Then run **Plugins: Sync**. The build puts the program in `clutch-native/v1/` under Rex's data
directory, outside the plugin's checkout. clutch.rex uses it from the next config load on.

### By hand

From a checkout of this repository:

```sh
go run ./cmd/install
```

It builds the program for this machine and prints where it put it. Rex's data directory is
`$REX_DATA_DIR`, else `$XDG_DATA_HOME/rex`, else `%LOCALAPPDATA%\rex` on Windows, else
`~/.local/share/rex`. Use `--dir DIR` to put the program somewhere else, and then give
clutch.rex its path: `native = "/path/to/clutch-native"`.

Installing again is safe while the helper runs. On macOS and Linux the new program is renamed
over the old one. On Windows the old one is moved aside and removed by a later install, once
nothing runs it. An identical build leaves the installed file alone.

## What it does

The program has four modes:

- `clutch-native serve` answers requests on standard input: file information, directory
  listings, creating and removing directories, moves, hard links, SHA-256, and process checks.
- `clutch-native lock PATH ID` holds clutch.rex's operation lock until standard input ends.
  It takes the same lock as clutch.rex's own Lua helpers, so the two exclude each other.
- `clutch-native run -- PROGRAM [ARG...]` runs a background job and records its process ID and
  exit status. On Windows neither it nor the program gets a console window.
- `clutch-native exec -- PROGRAM [ARG...]` runs a program with the helper's own standard
  streams and returns its exit status, also without a console window. Killing the helper kills
  the program, and on Windows everything the program started.

`clutch-native version` prints its version. On Windows the program is built as a GUI program,
so it prints nothing when you run it from a console.

The protocol, every operation and every error code are described in clutch.rex's
[docs/native-helper.md](https://github.com/kevinswiber/clutch.rex/blob/main/docs/native-helper.md).
Any program that speaks it can stand in for this one.

### Modes planned for removal

`exec` and `run` mainly exist because Rex on Windows opened a console window for every program
its server started. Rex has fixed that: snapshot 3365 opens none, while snapshot 3317 and
preview.3 still do. Once the fix is in a stable release, we plan to deprecate both modes.

- `exec` would then only make sure that killing the helper also ends everything the program
  started. Before dropping it we need to check that Rex does the same on a timeout.
- `run` would then only record the process ID a little earlier than clutch.rex does itself.

clutch.rex will stop using them first, and a later release of the helper will remove them. The
helper tells clutch.rex which modes it has, so clutch.rex falls back to starting programs
itself when one is missing. `serve` and `lock` stay. Until then, keep the helper on if your
version of Rex still opens windows.

## Tests

```sh
go vet ./...
go test ./...
```

The tests use real files and real processes. They check the lock against `flock`, `lockf` and
`perl` where those are installed, and on Windows against the `cmd` lines clutch.rex uses.
Some tests on Windows need permission to create symbolic links and skip without it.

## License

Apache-2.0. See [LICENSE](LICENSE).
