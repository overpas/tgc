# Coding

## General

- Don't edit the code that doesn't affect the task you are working on.
- Keep visibility minimal: export an identifier only when another package uses it.
- In error handling, return an `error` value or a custom result type. Use `panic` only for a
  programming error that no caller can handle.

## Go

### Naming

- Do not give domain types generic, ambiguous short names: `ChatProvisioner`, not `Manager`.
- Code outside a session driver uses no terms of one agent, such as the name of a Claude Code hook,
  so that another agent needs only a new driver. Source: user, in the part of
  `docs/architecture-plan.md` about other agents.
- A type name has an optional prefix part and a main part. Each part can have more than one word.
  The main part tells what the type is. The prefix tells its kind or characteristic. In
  `OwnedSession`, `Session` is the main part and `Owned` is the prefix. The package name counts as
  the prefix: `owned.Session`, not `owned.OwnedSession`.

### Concurrency

- Expose a channel or a subscription only when the caller needs live updates. Otherwise return the
  value from a plain call.
- Try not to create a root context or a goroutine that no one waits for. Take the context from the
  caller and create the root at the most upstream level you can. The code that starts a goroutine
  also stops it and waits for its end.

### Placement

- So that a change in Telegram, in an agent or in the system stays in one part of the code, choose
  the place of code from the responsibilities and boundaries in the layout part of
  `docs/architecture-plan.md`, and put it in the package that has the responsibility. Add a package
  when no package has it, or when parts on both sides of a boundary need the same code; the new
  package keeps each boundary and needs no entry in the plan. The risks part of the plan gives the
  limits on what the code may do. Source: user, who approved the plan.
- Before you add a helper for a standard library type, look for it in the standard library and in
  the packages of the module.
- Add a method only to a type that the function is about. `Logger.UploadReport()` is wrong, because
  uploading a report is not the work of a logger. Put the function on the report uploader, or call
  the uploader directly.

## Static analysis

- The static analysis gate must stay strict, so that a finding stops a change. Fix the code that a
  linter flags. A directive that silences a linter is a comment, so it is not permitted. Enforced
  by: the integrity gate, which rejects such a line and a change to the lint config.

## Dependencies

- Each dependency is a user decision. A change that adds a module to `go.mod` also adds it to the
  import allow list of the lint config, as a protected-path exception of its plan. Why (inferred):
  the program ships as one executable, so each module that it links is part of what a user trusts.
