# 11. Every gate runs unless the owner turns it off

## Decision

Every gate of `rumblestrip check` runs on every app, unless its owner turns it off in `.rumblestrip/gates.json`, saying why: `{"off": {"go-arch-lint": "why"}}`. The rules stay Rumblestrip's. The owner chooses which apply.

## Why

- Not every app is laid out like the template. A project that adopts Rumblestrip has its own layout and its own history. Forcing every gate on it leaves two bad choices: reshape the project, or not use Rumblestrip. Rumblestrip itself isn't judged as an app (ADR 12).
- **Off by choice, not by default.** A gate Rumblestrip adds later runs everywhere at once. With every gate off until turned on, a new protection would reach no app until someone thought of it.
- **The owner's alone.** The file is part of the harness: a change to it waits for the owner's approval, and CODEOWNERS holds it on GitHub. The agent writes the change the owner asks for, and the review sheet says which gate goes off or on, and why. The agent can't turn off what judges it (T2).
- **Never mistaken for green.** `rumblestrip check` prints a gate turned off as off, with why, and the run's summary lists it apart. A gate the file names must exist and say why, so a typo can't leave one on, and no choice goes unexplained.

## How

- In CI, the base's file decides, so a pull request can't turn off the gate that would fail it: a change to the file takes effect once the owner approved and it merged.
- A gate turned off gets no job, and the summary shows it as turned off by the owner, with why.

## Later

- A gate may skip some folders, where the gate allows it (#119).
- `rumblestrip init` may ask which gates to turn off.
