<div align="center">

# hop

**A fast, AI-agnostic project switcher for your terminal.**

Jump to any project by frecency, then drop into your editor, your AI assistant, or a custom action, without retyping paths.

[![CI](https://github.com/philippe-desplats/hop/actions/workflows/ci.yml/badge.svg)](https://github.com/philippe-desplats/hop/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/philippe-desplats/hop?sort=semver)](https://github.com/philippe-desplats/hop/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![Go Report Card](https://goreportcard.com/badge/github.com/philippe-desplats/hop)](https://goreportcard.com/report/github.com/philippe-desplats/hop)
[![OpenSSF Best Practices](https://www.bestpractices.dev/projects/13310/badge)](https://www.bestpractices.dev/projects/13310)

<img src="docs/demo.gif" alt="hop in action" width="720" />

</div>

Where [`zoxide`](https://github.com/ajeetdsouza/zoxide) stops at `cd`, `hop` keeps going: one keystroke takes you from "which project was that again" to "open, and start working".

## Why

`hop` is a single static binary that prints a target; a small shell function named `p` performs the `cd` (a child process cannot change its parent shell's working directory, the same model `zoxide` uses). Jumps learn from your habits through frecency, frequency plus recency, so the project you reach for most is one keystroke away.

The catch with most switchers is they stop at the jump. `hop` treats the jump as the start: from the interactive Hub you open the project in your editor, hand it to your AI assistant, peek at its git status, or run your own action, without ever leaving the keyboard.

## Features

- **Guided first-run setup** (`hop setup`): detects your project folders, editor and AI assistant, then indexes everything.
- **Instant jump by keyword**, ranked by frecency (`p api`).
- **Ordered multi-keyword matching** to narrow by sub-path (`p acme web`).
- **Interactive fuzzy Hub** with a per-project action menu: cd, editor, AI assistant, git, remote, file manager, tmux or zellij session, and your own custom actions.
- **AI-agnostic**: the assistant keys auto-detect Claude, Codex, Aider or Gemini, and you can pin a specific one in config.
- **Usable by AI agents**: `--json` output with a stable contract, and `hop init agents` to tell any agent how to use it.
- **Pin favorites** so they float to the top of the Hub, from the CLI or with a single key in the Hub.
- **Jump back** to where you were with `p -` (and `p -2`, `p -3`).
- **Forgets dead paths**: projects whose folder is gone are pruned.
- **Track any folder** in the search list, even without a git repo, with `hop track ~/Downloads` (it survives every rescan).
- **Import from zoxide** with `hop import --from zoxide`: keep your learned ranking when you switch.
- **Git worktree aware** (opt-in): index linked worktrees that live outside your roots, the usual `../project-feature` layout.
- **Multi-shell**: zsh, bash and fish, with TAB-completion of project names.
- **Adaptive light and dark themes**, UI in English, French, Spanish and Portuguese.
- **TOML configuration** with an interactive editor (`hop config`).

## Installation

### 1. Get the binary

```sh
# Homebrew
brew install philippe-desplats/tap/hop

# or with Go 1.25+
go install github.com/philippe-desplats/hop/cmd/hop@latest

# or without either: download the release binary for your OS/arch
curl -fsSL https://raw.githubusercontent.com/philippe-desplats/hop/master/install.sh | sh
```

The script verifies the SHA-256 checksum, installs to `~/.local/bin` (override with `HOP_INSTALL_DIR`), and prints what to do next.

hop runs on macOS and Linux (amd64 and arm64). Homebrew casks are macOS only, so on Linux install with `go install` or the script above.

### 2. Run the guided setup

```sh
hop setup
```

<div align="center">
<img src="docs/demo-setup.gif" alt="hop setup walkthrough" width="720" />
</div>

A short wizard detects your project folders (any home folder holding git repos, preselected), your editor (Cursor, VS Code, Zed, ...) and your AI assistant, writes `~/.config/hop/config.toml`, builds the index, and offers to wire the shell integration into your shell config for you. With no interactive terminal it falls back to sensible auto-detected defaults and prints the line to add manually. You can re-run it anytime, or adjust everything later with `hop config`.

### 3. Wire the shell integration

`hop setup` can do this for you. If you declined, or installed without running setup, add the matching line yourself, then open a new shell.

<details>
<summary><b>zsh</b> (<code>~/.zshrc</code>)</summary>

```sh
eval "$(hop init zsh)"
```
</details>

<details>
<summary><b>bash</b> (<code>~/.bashrc</code>)</summary>

```sh
eval "$(hop init bash)"
```
</details>

<details>
<summary><b>fish</b> (<code>~/.config/fish/config.fish</code>)</summary>

```sh
hop init fish | source
```
</details>

`--cmd NAME` picks a different function name (default `p`), and `p <TAB>` completes project names.

## Usage

```sh
p api            # jump straight to the best match (e.g. acme-api)
p acme web       # multiple keywords: narrow by ordered sub-path
p -              # jump back to the previous project (p -2, p -3 go further)
p                # open the interactive Hub (fuzzy list, up/down + Enter = cd)

hop pin web      # pin a project so it floats to the top of the Hub (marked with a star)
hop unpin web    # remove a pin
hop track ~/Downloads    # add any folder to the search list, even without git
hop untrack ~/Downloads  # remove it from the list again
hop import --from zoxide  # seed ranking from zoxide (add --dry-run to preview)
hop scan         # reindex on demand
hop clean        # forget projects whose folder no longer exists (add --dry-run to preview)
hop setup        # re-run the guided first-run setup
hop doctor       # configuration diagnostics, including the permissions of the state and config files
```

In the Hub, type to filter, `Tab` opens the action menu, and from there a single key fires an action: `z` editor, `c` AI assistant, `r` resume (when the assistant supports it), `g` git, `o` remote, `f` file manager, `t` tmux or zellij session, `p` pin, plus any custom action you defined. A custom action owns its key over the built-in one: with `key = "p"` in `[[actions.custom]]`, `p` fires your action and the pin entry leaves the menu, so pinning goes through `hop pin` instead. The `o` and `f` actions use `open` on macOS and `xdg-open` on Linux, and hide themselves when neither is available. The `t` action attaches (or creates) a session named after the project, never nests when you are already inside one, and is controlled by `[actions] multiplexer = "auto" | "tmux" | "zellij" | "off"` (it hides when the chosen multiplexer is not installed).

Keywords are ordered and each must appear in the path (the `zoxide` model). A freshly created project is found automatically: on a miss, `hop` reindexes once and retries before giving up.

`hop query` prints the resolved path as plain text (no cd, no sentinel), so you can compose it with other tools:

```sh
cd "$(hop query api)"           # cd without the p() function
hop query --list | fzf          # pipe every project into fzf
hop query --list --limit 5      # the top 5 only, no need for head
code "$(hop query acme web)"    # open the match in another tool
```

## Use it from an AI agent

An agent that can run a command can use `hop` to turn "the acme project" into a path. Print the usage block and paste it into the instruction file your agent reads (`AGENTS.md` or its equivalent, `hop` never writes there itself):

```sh
hop init agents
```

`--json` works on `query`, `scan`, `track`, `untrack`, `pin`, `unpin`, `clean`, `doctor` and `config` (read-only). `hop query` then returns every match, best first, instead of silently picking one:

```sh
hop query api --json --limit 2
```

```json
{"schema":1,"query":["api"],"ambiguous":true,"total":3,"matches":[
  {"name":"acme-api","path":"/p/work/acme-api","category":"work","score":0.91,"pinned":false,"tracked":false},
  {"name":"globex-api","path":"/p/work/globex-api","category":"work","score":0.88,"pinned":false,"tracked":false}
]}
```

(The real output is on one line.) `ambiguous` is true when the two best scores are closer than `[resolver] min_margin`, the test that makes `p` open the Hub instead of jumping. It is judged before `--limit` applies.

The contract:

- **Success** prints one JSON object on stdout and exits 0.
- **Failure** prints `{"schema":1,"error":{"code":"...","message":"..."}}` on stderr. It exits 2 for a wrong usage and 1 for anything else. The codes are `usage`, `unknown_command`, `json_unsupported`, `no_match`, `ambiguous`, `rejected_argument` and `internal`. Messages are always in English and may be reworded, so branch on the code.
- **`pin` and `unpin`** refuse an ambiguous keyword under `--json`, and return the candidates in `error.matches`. Run them again with the exact path.
- **`track` and `untrack`** print one status per path on stdout, even when a rejected path makes them exit 1.
- **`schema`** changes only when a field is renamed, removed or redefined. New fields can appear without notice.

`hop query` never records a visit, so an agent looking projects up does not change your ranking.

## Coming from zoxide

If you already run [zoxide](https://github.com/ajeetdsouza/zoxide), `hop import --from zoxide` seeds hop from your learned history so you do not start cold:

```sh
hop import --from zoxide --dry-run   # preview what would be imported
hop import --from zoxide             # do it
```

It reads `zoxide query --list --score` (the stable text interface, never the binary database). For each directory zoxide knows: a git repository hop does not already index is added to the search list and its rank is seeded, a directory hop already indexes is just re-ranked, and anything else is skipped. It always prints `imported N, tracked M, skipped K`, and needs the `zoxide` binary on `PATH`.

`hop` then ages frecency the way zoxide does: once the total rank mass passes an internal cap, every rank is scaled down and stale entries are dropped, so a project you used heavily last year stops outranking the one you are on today.

## Try it without touching your setup

The repository ships a self-contained playground. It indexes only a throwaway copy of `sample/projects` and keeps its index in a temp directory, so your real configuration and index are never touched.

```sh
source sample/demo.sh
p api        # jump straight to acme-api
p            # open the Hub, type to filter, Tab for actions
p -          # jump back
```

See [`sample/README.md`](sample/README.md) for details and for regenerating the demo GIF with [VHS](https://github.com/charmbracelet/vhs).

## Configuration

`hop setup` bootstraps the config from auto-detection; `hop config` opens an interactive editor for fine-tuning afterwards. The file `~/.config/hop/config.toml` (honoring `XDG_CONFIG_HOME`) is created automatically:

```toml
[ui]
language = "auto"        # auto (from $LANG), or en / fr / es / pt
theme = "auto"           # auto (detect terminal background), or light / dark

[ai]
tool = "auto"            # auto (first installed), or claude / codex / aider / gemini

[shell]
command = "p"            # name of the daily shortcut

[hub]
# tab: Tab opens the menu · shift: UPPERCASE keys act directly · enter: Enter opens the menu
action_access = "tab"

[actions]
editor = "zed"           # single executable for the "open in editor" action
show_tmux = false        # legacy: show the tmux action (superseded by multiplexer)
# multiplexer = "auto"   # t action: auto (tmux else zellij), tmux, zellij, or off;
                         # wins over show_tmux, hides when the chosen one is absent

# Optional custom actions, each adds a key to the menu:
# [[actions.custom]]
# key = "y"
# label = "open in Cursor"
# command = "cursor {path}"   # {path} and {name} are substituted
# needs_git = false
# in_terminal = false         # false: launch detached (GUI) · true: run in the shell after cd

[scan]
roots = ["~/Projects"]   # where to look for projects
max_depth = 7
ignore = ["node_modules", "vendor", "_archives"]
worktrees = false        # also index git worktrees living outside the roots (one git call per repo at scan time)

[resolver]
# Ranking weights for a one-shot jump, and the margin below which the Hub opens
# instead of guessing between close matches.
w_fuzzy = 0.6
w_frecency = 0.4
min_margin = 0.15
```

Most settings are re-read on every `p`, so they take effect immediately. The command name (`[shell] command`) is read when the integration is sourced, so it takes effect on the next shell start.

## How it works

- A git-repo-first scanner walks your roots, treating each git repository (and any leaf project folder) as a target.
- Frecency ranks targets by how often and how recently you visit them.
- The Hub (built on [Bubble Tea](https://github.com/charmbracelet/bubbletea)) renders the fuzzy list and the per-project action menu.
- State (index, frecency, pins) is owned by a single store with atomic, lock-guarded JSON writes.

## Development

```sh
go build ./...
go test ./...
go vet ./...
```

## Contributing

Bug reports, feature ideas and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md) for how to report issues, the contribution flow, and the requirements a change must meet to be merged.

## Security

See [SECURITY.md](SECURITY.md) for how to report a vulnerability and the project's supply-chain posture.

## Acknowledgements

`hop` is inspired by [zoxide](https://github.com/ajeetdsouza/zoxide). The print-a-target shell model, the frecency ranking, and the rank-aging algorithm all build on the ground zoxide broke; `hop` extends that idea past `cd` into per-project actions. If you only want a smarter `cd`, zoxide is excellent, and `hop import --from zoxide` carries your history over. Thanks also to the [Charm](https://github.com/charmbracelet) projects (Bubble Tea, Lip Gloss) that power the interactive Hub.

## License

[MIT](LICENSE)
