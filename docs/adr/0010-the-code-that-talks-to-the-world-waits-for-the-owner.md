# 10. The code that talks to the world waits for the owner

## Decision

A change to a module's infra or to the platform waits for the owner's approval, as a change to the spec does. A slice does no I/O and imports no third-party package, so all the code that reaches files, networks, databases, logins and credentials sits in those two places. It is ADR 9's one exception: the owner reads that code.

## Why

- The owner reads the spec, not the code (ADR 9). Most code is safe to merge on the checks alone. Code that reaches outside the program is not: a wrong call there leaks data, deletes it or opens access, and no test of the spec shows it.
- The trigger must be deterministic. A model judging what is sensitive can be talked out of it, and the agent is the one writing the change. A path is a fact.
- A path alone is a door the agent can walk around: it could do the I/O in a slice. So the layout closes the slice. go-arch-lint refuses a third-party package there, and depguard the standard library's I/O and crypto. A database driver, an SSO client or a security library has nowhere to go but the infra or the platform.
- A list of forbidden libraries could never name every driver and SDK. Refusing every third-party package in a slice needs no list.

## How

- `rumblestrip guard` reports each file it changes under `internal/<m>/internal/infra/` and `internal/platform/` as the owner's (`protected-io`). The review sheet lists it, and the owner's approval holds it while the file stays as approved.
- Their tests stay free: mutation and the spec's proof judge a test.

## Later

- A label or a box in the pull request may raise a change to the owner too, never lower it (#113).
- The contract and `cmd/` can still do I/O: they wire the modules. A rule for them waits for a case.
