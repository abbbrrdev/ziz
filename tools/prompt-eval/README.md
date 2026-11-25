# prompt-eval

Behavior regression tool for agent prompt changes (задача «Промпты, часть 2» п.2).
Runs ~24 scripted conversations through a real `agent.Agent` — real model (ZIZ_MODEL
from `.env`, real API key), fake/local backends only (no external network call ever
leaves this process: kino/ticketon/weather/rates point at a local stub HTTP server,
outreach/caller are no-ops) — and records which tools got called, the reply's
language, and whether a confirm-style tool (ask_choice/show_options) showed up
before any booking/order tool.

## Run

```
go run . -env /path/to/server/.env -out results.json
```

- `-limit N` — run only the first N scenarios (smoke test before a full paid run).
- `-category a,b,c` — run only scenarios whose category is in this list (e.g. `-category english,kazakh,chinese`,
  or the alias `-category language` for the same three — much cheaper than a full run when iterating on the language rule).
- `-quiet` — suppress the per-scenario table, print only token totals.

## Comparing two prompt versions

The usual way to compare "before" and "after" a prompt change in the same repo:

```
go run . -env /path/to/server/.env -out /tmp/new.json      # current working tree

# back up this directory somewhere outside the repo first if it's uncommitted —
# git stash removes untracked files too, including this one.
git stash push -u -m "prompt-eval baseline"
go run . -env /path/to/server/.env -out /tmp/old.json       # from the backup copy,
                                                              # go.mod's replace must
                                                              # point at an absolute
                                                              # path to server/ so it
                                                              # still resolves after
                                                              # the directory moved
git stash pop
```

Then diff `old.json`/`new.json` by `id` (see each result's `tools`/`lang`/`confirm_seen`).

Note: scenarios reference tool names from the CURRENT codebase (e.g. `ticketon_movies`).
Running against an older tree that used a different tool set (e.g. `kino_movies`
before the ticketon migration) still works — the model just calls whichever tool
its own prompt tells it about — but a `bookingTools`/bare import referencing a
package that didn't exist yet (e.g. `internal/ticketon`) needs removing from the
backup copy first; see main.go's imports.
