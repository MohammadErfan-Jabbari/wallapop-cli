# wallapop-cli

Terminal client for the Wallapop marketplace: search and inspect listings, track them over time, and talk to sellers, all against Wallapop's unofficial web API.

This file is the single source of instructions for both Claude Code and Antigravity (`CLAUDE.md` is a symlink to `AGENTS.md`).

## What this repository is

This is Erfan's fork of `Microck/wallapop-cli`, a Go command-line client for Wallapop's unofficial web API. The remote `origin` is `MohammadErfan-Jabbari/wallapop-cli` and `upstream` is `Microck/wallapop-cli`. The `## Language` section below is upstream's glossary. Use its words for things, such as Item, Watch, Check, Event and Sink.

The fork exists for Wallopy, Erfan's Wallopop deal-hunting bot in Oikos (`MohammadErfan-Jabbari/oikos`). Oikos's `wallapop` and `wallopy` skills drive this binary on epix, and Oikos ADR 0010 records the decisions behind it. The fork adds `user extra-info`, `offer accept` and `offer counter`. Upstream's ADR 0002 and `docs/cli-spec.md` section 13 still say that accepting an offer is out of scope. In this fork Erfan decided otherwise.

## Commands

Run these from the repository root. `go` is at `/home/linuxbrew/.linuxbrew/bin/go` on dev, and `go.mod` needs Go 1.25 or newer.

```sh
gofmt -l .                                                # prints nothing when formatting is clean
go vet ./...
go run honnef.co/go/tools/cmd/staticcheck@latest ./...
go test ./... -count=1                                    # the whole suite, offline, about 4 s
go test ./internal/cli -run 'TestOfferAcceptPatchesStatus$' -count=1 -v   # one test
go test -short ./...                                      # skips TestBinaryContract, which builds the binary
make check                                                # vet, staticcheck, tests and gofmt, as CI runs them
make docs                                                 # regenerates docs-site/content/docs/reference from the cobra tree
make docs-check                                           # fails when that reference is stale
```

Run `make docs` after you add or change a command or a flag, and commit the regenerated reference with the change. CI's `make docs-check` fails otherwise.

`make build` writes `bin/wallapop` with the Galleton session engine embedded. It runs `go run ./cmd/bundle-galleton` first, which downloads the pinned Galleton module once and writes `internal/galleton/bundle/*.bin` and `payload_*.go`. Git ignores both. A plain `go build` has no engine, and it builds one on its first authenticated use.

Build the binary for epix from a clean copy of `main`, with a version string that is not a plain `vX.Y.Z`:

```sh
go run ./cmd/bundle-galleton && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags galleton_bundle -ldflags "-X main.version=v0.6.0-wallopy.2" -o /tmp/wallopy-release/wallapop ./cmd/wallapop
```

The version matters. `wallapop update` targets `MohammadErfan-Jabbari/wallapop-cli` releases (`internal/updater/updater.go`), and it treats only a plain `vX.Y.Z` as a stable build it may auto-check or replace (`internal/cli/update.go`). Stamping fork builds like `v0.6.0-wallopy.2` keeps `updater.Stable` false so interactive sessions skip automatic update checks.

## Architecture

- `cmd/wallapop` is the entry point. `cmd/bundle-galleton` generates the embedded engine, and `cmd/docsgen` generates the command reference.
- `internal/cli` has one file per noun. `root.go` registers every command on an `App`, which holds the config, the client and the printer. Output goes through `internal/output`, which renders `json`, `jsonl`, `pretty` and `toon` and maps errors to exit codes 0 to 7.
- `internal/wallapop` is the API client. `client.go` sets the request headers and turns HTTP failures into error kinds. Only a 429, a non-JSON 403 (bot protection) and Wallapop's code 100 on opening a conversation are "blocked", exit 5. A JSON or empty 403 is Wallapop refusing the action, exit 1. A 401, 403 or 429 names the HTTP status and Wallapop's own code and message (issue #19).
- `internal/galleton` runs the Galleton session engine as a separate process that owns the encrypted vault and renews the session every 240 seconds (`adapter.json`). Upstream's ADR 0003 and `docs/galleton.md` explain the lifecycle.
- `internal/watch` diffs a Watch's target against the last state. `internal/store` keeps watches, seen items and events in SQLite. `internal/sink` delivers events to ntfy, a webhook or an `exec` command. A Check delivers to sinks before it commits, so a crash emits the same events again rather than losing them.
- `internal/mcp` serves the read commands over MCP on stdio.
- `internal/fakewallapop` is the fake Wallapop server every test runs against, with recorded fixtures and an isolated XDG home. No test calls the live API. A new endpoint gets a fake handler and a failing test before the code.

## Keeping the fork mergeable

Every Monday `oikos upkeep` on dev merges `upstream/main` into a scratch worktree, runs `CGO_ENABLED=0 go build ./cmd/wallapop`, `go vet ./...` and `go test ./...`, and tells Erfan about a conflict or a failure. To keep that merge clean:

- Put fork code in new files, as `internal/wallapop/extrainfo.go`, `internal/wallapop/offers_ext.go`, `internal/cli/offers_ext.go` and `internal/fakewallapop/ext.go` do.
- Edit an upstream file only to register new code, with one line of its own, as in `internal/cli/root.go` and `internal/cli/item.go`.
- Keep fork-only documents in paths upstream never uses: `CLAUDE.md` (symlink to `AGENTS.md`), `.claude/` and `docs/fork/`. Preserve upstream's `## Language` section inside `AGENTS.md` intact on merges, and never edit upstream's ADRs or `docs/cli-spec.md` for a fork-only decision.
- Bring upstream in with a merge commit, never a squash, so `upstream/main` stays an ancestor of `main`.
- Offer a change that is not specific to Wallopy upstream as well, such as a bug fix or a header fix. Each change Microck takes is one diff the fork stops carrying.

Do not add a read-only lock such as `WALLAPOP_READ_ONLY`. Erfan rejected it on 2026-12-02 (Oikos ADR 0010).

## Live checks

Erfan's Wallapop login lives on epix only (Oikos ADR 0010), so dev has no session. Anonymous reads work from dev: `search`, `item show`, `item images` and `user show`. Pass `--lat 40.4168 --lng -3.7038` to `search`, because without a profile location it exits 2. Run a live check of a command that needs the login on epix, and only read unless Erfan asks for the write.

## Development workflow

Development runs on the factory. Start each task with `/factory:poteto-mode`. Every change goes through a pull request on `MohammadErfan-Jabbari/wallapop-cli`, opened ready for review by the factory's `opening-a-pr` playbook, never against `Microck/wallapop-cli` by accident. An independent verifier checks each pull request as the factory's `shipping` playbook says, and the agent merges it once the checks pass. Stage files by path.

## Language

### Marketplace

**Item**:
A single listing on Wallapop, identified by its 12-character hash. The numeric id in web URLs is an alias that resolves to the hash.
_Avoid_: Listing, product, ad, post

**Seller**:
The Wallapop user who published an Item. The same person is a **User** when viewed on their own, outside an Item.
_Avoid_: Owner, vendor

**Search**:
A keyword query plus a set of Filters, always centred on a Location.
_Avoid_: Query (that is only the keyword part)

**Filter**:
One constraint on a Search: price range, distance, condition, category, or a category-specific attribute such as a car's brand.

**Location**:
A latitude/longitude pair with a radius. Every Search has one; the default comes from the active Profile.

**Category**:
Wallapop's own taxonomy node for Items. Category-specific Filters exist only under some Categories.

### Tracking

**Watch**:
A saved instruction to observe one target (a Search, an Item, or a Seller) and report changes. Lives locally, never on Wallapop's servers.
_Avoid_: Alert (that is Wallapop's Saved search, the `alert` noun), tracker, monitor, subscription

**Check**:
One run of a Watch: fetch the current state, compare it with the last stored state, emit Events, store the new state. Idempotent.
_Avoid_: Poll, tick, scan

**Event**:
One observed change produced by a Check: new Item, price changed, reserved, sold, removed, Seller listed something.
_Avoid_: Notification (that is the delivery, not the change), alert (a Saved search)

**Sink**:
A destination an Event is delivered to besides stdout: ntfy, webhook, or an executable.
_Avoid_: Notifier, channel, target

**Saved search**:
Wallapop's server-side search alert, owned by the account. Distinct from a Watch. The CLI
exposes it as the `alert` noun (`alert list`, `watch add search --from-alert`).

### Account

**Profile**:
One named Wallapop account known to the CLI, with its Session and default Location. One Profile is the default.
_Avoid_: Account (ambiguous with the Wallapop account itself), user

**Session**:
The imported web authorization that lets the CLI act as a Profile's account. Galleton manages its cookies and rotated credentials; the CLI stores a session reference and device id.
_Avoid_: Credentials, cookies, login, token

**Access token**:
A five-minute bearer token minted from a Session, sent on every authenticated API call. Disposable; never stored as the secret.
_Avoid_: Session token, JWT

**Favorite**:
An Item the account has marked on Wallapop. Server-side, unlike a Watch.

### Chat

**Conversation**:
A Wallapop chat thread between the account and one other User about one Item.
_Avoid_: Chat, thread, room, channel (the PubNub channel is an implementation detail)

**Message**:
One text entry inside a Conversation, sent by either side.
