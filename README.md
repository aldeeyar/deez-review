# deez-review

Review git branches with [Claude Code](https://docs.claude.com/en/docs/claude-code/overview) or [Codex](https://github.com/openai/codex) from your terminal, keep a history of reviews, and ask follow-up questions about each one.

[Русская версия](README.ru.md)

- **TUI**: a list of recent reviews, a form to start one, and a review screen with a chat.
- **Background reviews**: a review keeps running after you close the TUI.
- **Claude or Codex**: pick the engine in the settings (`s` in the TUI) and switch any time; each review remembers which one made it.
- **Follow-up questions** go to the same session as the review, so the reviewer remembers what it found. If that session is gone (old sessions get deleted), a new one starts with the report as context.
- **Any agent and model**: a read-only reviewer is built in; with Claude you can use your own Claude Code agent. The model can be picked per review.
- **English or Russian** interface and reports.

## Requirements

- [Claude Code CLI](https://docs.claude.com/en/docs/claude-code/setup) (`claude`) or [Codex CLI](https://github.com/openai/codex) (`codex`), signed in
- `git`
- macOS or Linux
- Go 1.24.2+ only if you install with `go install`

## Install

With Go:

```sh
go install github.com/aldeeyar/deez-review@latest
```

The binary lands in `$(go env GOPATH)/bin` (usually `~/go/bin`); make sure it is in your `PATH`.

Or download a binary for your platform from [Releases](https://github.com/aldeeyar/deez-review/releases), unpack it and put `deez-review` somewhere in your `PATH`.

## First run

Run `deez-review` (or `deez-review doctor`) once. It:

1. checks that `claude` or `codex` and `git` are installed (if only `codex` is installed, it becomes the engine);
2. creates the config and data directories;
3. writes a default config; with Claude, if you already have an agent named `code-reviewer` in `~/.claude/agents`, it is selected automatically;
4. warns if the binary is not reachable from `PATH`;
5. moves review history left by the earlier `review` tool, if any.

The config is written only when the checks pass, so until then every start checks again. Run `deez-review doctor` any time to check the setup again.

To get the interface and reports in Russian, add `--lang ru` on the first run (it is saved to the config) or change `language` in the config later.

## Usage

Inside a git repository:

```sh
deez-review                          # open the TUI
deez-review feature/login            # review a branch against the default branch, print the report
deez-review feature/login develop    # ...against another base branch
deez-review -m sonnet feature/login  # with a specific model
deez-review --engine codex feature/login  # with another engine for this run
deez-review ask <id> "Why is this a bug?"
deez-review --lang ru                # use another language for this run
deez-review version
```

A branch is compared with `git diff base...branch`, so only the branch's own commits are reviewed. If your local branch has commits that are not pushed yet, the local branch is reviewed; otherwise `origin/<branch>`.

### TUI keys

| Screen | Keys |
|---|---|
| List | `n` new review · `enter` open · `d` delete (stops a running review) · `s` settings · `r` refresh · `q` quit |
| Settings | `tab`/`↑↓` move between fields · `←→` choose engine or language · `enter`/`ctrl+s` save · `esc` back |
| New review | `tab`/`↑↓` move between fields · `←→` choose the model · `enter` on base or model starts · `ctrl+s` start · `esc` back |
| Review | `enter` ask · `alt+enter` new line · `tab` switch between input and text · `pgup`/`pgdn` scroll · `esc` back |

The optional **task description** (for example the ticket text) is passed to the reviewer, which then also checks that the change does what the task asks.

## Configuration

Change the settings in the TUI (`s`) or edit `~/.config/deez-review/config.json` (or `$XDG_CONFIG_HOME/deez-review/config.json`):

```json
{
  "language": "en",
  "engine": "claude",
  "claude": { "agent": "", "model": "" },
  "codex": { "model": "" }
}
```

| Key | Meaning |
|---|---|
| `language` | `en` or `ru`: interface and report language |
| `engine` | `claude` or `codex`: which CLI reviews new branches. Follow-up questions always go to the engine that made the review |
| `claude.agent` | `""` uses the built-in reviewer. A name uses your Claude Code agent from `~/.claude/agents`, the repository's `.claude/agents`, or a plugin (`plugin:agent`) |
| `claude.model` | Default Claude model: `opus`, `sonnet`, `haiku`, `fable` or a full model name. `""` keeps the agent's model; the TUI form then preselects the model of your last review |
| `codex.model` | Default Codex model. `""` keeps the model from your Codex config |

Codex always uses the built-in reviewer and runs in a read-only sandbox.

Reviews are stored in `~/.local/share/deez-review/` (or `$XDG_DATA_HOME/deez-review/`), one directory per review.

### Using your own agent (Claude)

Any Claude Code [subagent](https://docs.claude.com/en/docs/claude-code/sub-agents) works. Give it read access (`Read`, `Grep`, `Glob`, `Bash`) and set its name in `agent`. The reviewer may run only `git diff`, `git log`, `git show` and `git grep` without asking; nothing that changes files.

## Development

```sh
make check   # gofmt, go vet, staticcheck (if installed), tests with -race
make build   # bin/deez-review
make cross   # release binaries for darwin/linux × amd64/arm64 into dist/
```

Releases are built by GoReleaser when a `v*` tag is pushed.

## License

MIT
