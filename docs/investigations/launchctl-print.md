# launchctl: print, bootstrap and bootout

The background run reads the state of its launchd agent from `launchctl print` and loads it with
`launchctl bootstrap`. Each result below is a measurement of 2026-12-08 on macOS 26 (Darwin 25.6),
with the tool at `/bin/launchctl` and a throwaway agent of the owner. It is valid only for that
version until a test repeats it.

## Print

- A service that is not loaded: the exit code is 113, and the output says that launchd could not
  find the service.
- A running service: the first `state = ` line in the output is at the top level of the service,
  and it says `running`. The line `pid = N` follows it. Nested sections can repeat key names.
- A loaded service that does not run: the first `state = ` line says `not running`, and no `pid = `
  line follows.
- A service that has just been loaded runs under the state `xpcproxy` for a moment. It has a pid
  then.

## Bootstrap and bootout

- `bootout` returns when the service has ended. A `bootstrap` right after it succeeded in five of
  five tries with no wait.
- A `bootstrap` of a service that is already loaded fails with exit code 5 and the text
  "Bootstrap failed: 5: Input/output error".
