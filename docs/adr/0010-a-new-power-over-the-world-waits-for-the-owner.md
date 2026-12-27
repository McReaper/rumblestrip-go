# 10. A new power over the world waits for the owner

## Decision

A change that gives a package of the app a power over the world it didn't have waits for the owner's approval, as a change to the spec does. A power is what capslock names: reaching the network, reading and writing files, running other programs, making system calls, and the like. It is ADR 9's one exception: the owner reads that change.

## Why

- The owner reads the spec, not the code (ADR 9). Most code is safe to merge on the checks alone. Code that reaches outside the program is not: a wrong call there leaks data, deletes it or opens access, and no scenario shows it.
- The trigger must be deterministic. A model judging what is sensitive can be argued with, and the agent that writes the change is the one arguing. Claude Approvals' own docs say the same: on sensitive changes, ask a person through a rule that reads no model.
- A folder is a poor proxy. Most features touch the infra to store something, and the owner would reread ordinary code. Code that does I/O outside the infra would slip through. A list of libraries could never name every driver and SDK.
- A Go program reaches the world only through a known set of doors: the standard library's I/O, and cgo, `unsafe`, `//go:linkname`, `plugin` and reflection. Rumblestrip refuses the first four. capslock follows every call to those doors, through the app's code and its libraries, and reports reflection it can't follow as a power of its own.

## How

- `rumblestrip guard` runs capslock on the change's base and head, and compares what each package of the app can do on its own: by calling the standard library or a library, not only another package of the app. A package that gains a power is the owner's (`protected-capability`), one line a package on the review sheet.
- A change that only uses the powers the program had merges on its checks.
- A change that moves the dependencies and no production Go file gains a power only through a library the app already called. One that stays inside the program merges on its checks: bypassing Go's type safety, reflection, the runtime, reading the system's state. The owner couldn't judge it, and it reaches no file, network or other program. One that reaches outside still waits, and the sheet names the library it comes through.
- When capslock can't analyse the module, code that doesn't build or a Go newer than its own, the change waits for the owner.
- capslock runs only when a production Go file or the dependencies change.

## What it misses

- What a change does with a power the program had: a filter that shows the wrong notes, a file opened wider. The tests judge it.
- A library that, on an update, starts bypassing Go's type safety or using reflection: the tests and the week Renovate waits after a release judge it.
- capslock over-reports: it assumes every branch can run. A library call can bring several powers at once, and the owner reads them all.
- capslock's call graph links each callback to every call of its type, and counts all of net/http as the network. A package has a power on its own when some path to it never comes back into the app. capslock's graph holds every path. A power only the graph shows stands at the package's folder, with no line. `internal/platform/capslock/safe.cm` names the standard library's functions known to report a power they lack, each proven by `guard-capability`. One not yet named still reaches the owner, and so does a named one a new Go renames.

## Later

- A label or a box in the pull request may raise a change to the owner too, never lower it (#113).
- A model may raise a change to the owner on what capslock can't see, never clear one.
