# deez-review

Review git branches with [Claude Code](https://docs.claude.com/en/docs/claude-code/overview) or [Codex](https://github.com/openai/codex) from your terminal, keep a history of reviews, and ask follow-up questions about each one.

[Русская версия](README.ru.md)

- **TUI**: a list of recent reviews, a form to start one, and a review screen with a chat.
- **Background reviews**: a review keeps running after you close the TUI.
- **Claude or Codex**: pick the engine in the settings (`s` in the TUI) and switch any time; each review remembers which one made it.
- **Follow-up questions** go to the same session as the review, so the reviewer remembers what it found. If that session is gone (old sessions get deleted), a new one starts with the report as context.
- **Any agents and model**: a read-only reviewer is built in, plus popular open-source review agents; you can pick one or several (merged or in parallel), including your own Claude Code agents, for Claude and for Codex. The model can be picked per review.
- **English, Russian or Dutch** interface and reports.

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

### Install with an AI agent

Give your coding agent (Claude Code, Codex, …) this request:

> Install deez-review from https://github.com/aldeeyar/deez-review following "Steps for an AI agent" in its README.

#### Steps for an AI agent

Run these in a shell, in order. Stop and ask the user where a step says so: never sign in, install system packages or edit shell profiles on their behalf without asking.

1. **Platform.** `uname -s` must be `Darwin` or `Linux`. Otherwise stop: other systems are not supported.
2. **Prerequisites.** `git --version` must work. At least one of `claude --version` and `codex --version` must work. If neither does, stop and ask the user to install and sign in to [Claude Code](https://docs.claude.com/en/docs/claude-code/setup) or [Codex](https://github.com/openai/codex).
3. **Go.** `go version` must report go1.24.2 or newer (go1.25, go1.26… are all fine). If Go is missing or older, ask the user before installing or upgrading it (`brew install go` on macOS, or https://go.dev/dl/).
4. **Install.** `go install github.com/aldeeyar/deez-review@latest`
5. **PATH.** The binary was installed into `dir="$(go env GOBIN)"`, or `dir="$(go env GOPATH)/bin"` if that is empty. Compare `command -v deez-review` with `"$dir/deez-review"`:
   - the same: nothing to do;
   - empty: ask the user whether to add `export PATH="$PATH:$dir"` to their shell profile (`~/.zshrc` or `~/.bashrc`);
   - another path: an older copy comes first in `PATH`; tell the user and ask whether to remove it or put `$dir` earlier.

   Until then, run it as `"$dir/deez-review"` in the next steps.
6. **Set up.** `deez-review doctor </dev/null`. It is non-interactive, creates the config and exits 0 when everything is ready. Add `--engine codex` if only `codex` is installed, and `--lang ru` or `--lang nl` if the user wants Russian or Dutch. A line starting with `!` is a warning (for example, `gh` not found is fine). A line starting with `✗` and exit code 1 mean a step failed: fix what it names and run it again.
7. **Check.** `deez-review version` prints a version. Without a release tag it is a Go pseudo-version such as `v0.0.0-20261208123534-135ecdffaa3d` (date and commit): that is normal.
8. **Report.** Tell the user that it is installed and how to use it: run `deez-review` inside a git repository to open the TUI (`n` new review, `s` settings), or `deez-review <branch>` / `deez-review <PR link>` to print a report. Mention that [`gh`](https://cli.github.com) is optional: with it, PR links also get the PR's base branch and description.

Do not start a review as a test: it spends the user's Claude or Codex usage.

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
deez-review https://github.com/acme/app/pull/42  # review a pull request by its link
deez-review -m sonnet feature/login  # with a specific model
deez-review --engine codex feature/login  # with another engine for this run
deez-review ask <id> "Why is this a bug?"
deez-review --lang ru                # use another language for this run
deez-review version
```

A branch is compared with `git diff base...branch`, so only the branch's own commits are reviewed. If your local branch has commits that are not pushed yet, the local branch is reviewed; otherwise `origin/<branch>`.

### Reviewing a pull request

Give a PR link instead of a branch (on the command line or in the TUI's "Branch" field), from any folder: `deez-review https://github.com/acme/app/pull/42`. deez-review finds a clone of the PR's repository by its `origin`: the current folder (or the TUI's "Repository"), then the folders of earlier reviews, then the folders in [`repo_dirs`](#configuration). Without a clone, it clones the repository into `~/.local/share/deez-review/repos/<host>/<owner>/<repo>` (with `gh` if it is installed, so private repositories work after `gh auth login`; otherwise with `git`) and reuses that clone next time. It then fetches the PR's head into `origin/pr/<n>` (it works for PRs from forks too; your working tree and checked-out branch are untouched) and reviews it. Nothing is posted to the PR.

If the [GitHub CLI](https://cli.github.com) (`gh`) is installed and logged in, the PR's base branch is used as the base and its title and description as the task description, unless you give your own. For GitHub Enterprise, log in with `gh auth login --hostname <your host>`. Without `gh`, PR links still work: the base is the default branch and there is no description.

### TUI keys

| Screen | Keys |
|---|---|
| List | Reviews are cards, repositories are listed on the left (the one you started in is selected). `←↓↑→` or `h j k l` move between cards; `←`/`h` from the first column goes to the repositories, where `↑↓`/`j k` filter the cards and `→`/`l`/`enter` go back; `tab` switches between them; `[` `]` change the repository (also when the terminal is too narrow for the list) · `enter` open · `n` new review (in the selected repository) · `d` delete (stops a running review) · `s` settings · `r` refresh · `q` quit |
| Settings | `tab`/`↑↓` move between fields · `←→` choose engine, language, strategy or model · `enter`/`space` on "Agents" opens the agent list · `enter`/`ctrl+s` save · `esc` back |
| Agent list | `↑↓`/`j k` move · `space` check (none = built-in) · `/` filter by name · `enter` done (on "custom…": type a name) · `esc` cancel |
| New review | `tab`/`↑↓` move between fields · `enter` on base starts · `ctrl+s` start · `esc` back. "Advanced settings" (`enter`/`space` to show) sets the engine, report language, agents, strategy and model of this review only; they start from the settings, which stay unchanged |
| Review | `enter` ask · `alt+enter` new line · `tab` switch between input and text · `↑↓`/`pgup`/`pgdn` scroll · `ctrl+f` (or `f` from the text) suggestions · `esc` back |
| Suggestions | The review split into cards, one per change it asks for. `←↓↑→`/`h j k l` move · `enter` open a card · `space` pick several · `c` copy the prompt for a coding agent · `a` run the agent · `R` split again · `esc` back |

**Mouse.** Click a card to select it and again to open it; click a repository, a field, an option or a hint at the bottom (`n new`, `esc back`…) to use it; the wheel scrolls. To select text with the mouse, hold `Option` (macOS) or `Shift` (most Linux and Windows terminals).

**Suggestions.** In a finished review, `ctrl+f` shows its suggestions as cards. The first time, the review's engine and model split the report into separate changes (one short extra call); the result is saved with the review. Each card has a severity, the place in the code, the problem and the fix, and a ready prompt for a coding agent: `c` copies it (for picked cards, one prompt for all), `a` runs Claude Code (or Codex, if it made the review) interactively in the repository to make the change. Before that, deez-review shows that the branch will be switched to the reviewed one and, if there are uncommitted changes, asks to put them in `git stash` (`s`) or commit them (`c`, tracked files only; untracked files stay in the folder). It first checks that the branch can be checked out, so nothing is stashed or committed in vain. When you quit the agent, you are back in deez-review; it does not switch back and nothing is committed or pushed.

The optional **task description** (for example the ticket text) is passed to the reviewer, which then also checks that the change does what the task asks.

## Configuration

Change the settings in the TUI (`s`) or edit `~/.config/deez-review/config.json` (or `$XDG_CONFIG_HOME/deez-review/config.json`):

```json
{
  "language": "en",
  "engine": "claude",
  "multi_agent": "merge",
  "claude": { "agents": [], "model": "" },
  "codex": { "agents": ["ecc-go-reviewer", "wshobson-security-auditor"], "model": "" },
  "repo_dirs": ["~/go/src"]
}
```

| Key | Meaning |
|---|---|
| `language` | `en`, `ru` or `nl` (Dutch): interface and report language |
| `engine` | `claude` or `codex`: which CLI reviews new branches. Follow-up questions always go to the engine that made the review |
| `multi_agent` | `merge` or `parallel`: how several agents work together (see below) |
| `claude.agents` | `[]` uses the built-in reviewer, `["auto"]` picks [by the changed files](#automatic-choice). Names of [built-in agents](#built-in-agents) or your Claude Code agents from `~/.claude/agents`, the repository's `.claude/agents`, or a plugin (`plugin:agent`, only alone). The old `"agent": "name"` is still read |
| `claude.model` | Default Claude model: `opus`, `sonnet`, `haiku`, `fable` or a full model name. `""` keeps the agent's model; the TUI form then preselects the model of your last review |
| `codex.agents` | Same as `claude.agents`; Codex has no agents of its own, so it follows their instructions. Plugin agents don't work here |
| `codex.model` | Default Codex model; the settings offer the models your Codex lists. `""` keeps the model from your Codex config |
| `repo_dirs` | Optional folders searched (3 levels deep) for a clone of a PR's repository before cloning it, e.g. `["~/go/src", "~/work"]` |

Codex runs in a read-only sandbox.

Reviews are stored in `~/.local/share/deez-review/` (or `$XDG_DATA_HOME/deez-review/`), one directory per review.

### Using your own agent

Any Claude Code [subagent](https://docs.claude.com/en/docs/claude-code/sub-agents) works. Give it read access (`Read`, `Grep`, `Glob`, `Bash`) and pick it in the settings (`s`, "Agents"): the list shows the built-in agents and those from `~/.claude/agents`; choose "custom…" to type another name, such as a plugin agent (`plugin:agent`) or a repository agent. With Codex, the agent file's text (without the frontmatter) becomes the reviewer's instructions. The reviewer may run only `git diff`, `git log`, `git show` and `git grep` without asking; nothing that changes files.

## Built-in agents

Besides the built-in reviewer, deez-review ships popular open-source review agents, embedded as published (MIT; each repository's license is in `internal/agent/catalog/`):

| Agent | Focus | Source |
|---|---|---|
| `ecc-code-reviewer` | General review: correctness, security, quality | [affaan-m/ECC](https://github.com/affaan-m/ECC) |
| `ecc-go-reviewer` | Idiomatic Go, concurrency, error handling | [affaan-m/ECC](https://github.com/affaan-m/ECC) |
| `wshobson-code-reviewer` | Security, performance, production reliability | [wshobson/agents](https://github.com/wshobson/agents) |
| `wshobson-security-auditor` | Security audit, OWASP | [wshobson/agents](https://github.com/wshobson/agents) |
| `wshobson-architect-review` | Architecture and design | [wshobson/agents](https://github.com/wshobson/agents) |
| `voltagent-code-reviewer` | General review checklist | [VoltAgent/awesome-claude-code-subagents](https://github.com/VoltAgent/awesome-claude-code-subagents) |

They run with read-only tools whatever their original frontmatter says. Pick one or several in the settings.

Language reviewers, all from [affaan-m/ECC](https://github.com/affaan-m/ECC), cover the 15 most used languages (TIOBE, December 2026, minus languages nobody reviews this way such as Visual Basic or Scratch, plus TypeScript, Kotlin and Ruby):

| Agent | Languages (files) |
|---|---|
| `ecc-go-reviewer` | Go (`.go`) |
| `ecc-python-reviewer` | Python (`.py`, `.pyi`) |
| `ecc-typescript-reviewer` | TypeScript and JavaScript (`.ts`, `.tsx`, `.js`, `.jsx`, `.mjs`, `.cjs`…) |
| `ecc-java-reviewer` | Java (`.java`) |
| `ecc-kotlin-reviewer` | Kotlin (`.kt`, `.kts`) |
| `ecc-csharp-reviewer` | C# (`.cs`) |
| `ecc-cpp-reviewer` | C++ and C (`.cpp`, `.cc`, `.h`, `.c`…; there is no openly licensed C-only reviewer) |
| `ecc-rust-reviewer` | Rust (`.rs`) |
| `ecc-php-reviewer` | PHP (`.php`) |
| `ecc-ruby-reviewer` | Ruby (`.rb`, `.rake`) |
| `ecc-swift-reviewer` | Swift (`.swift`) |
| `ecc-flutter-reviewer` | Dart / Flutter (`.dart`) |
| `ecc-database-reviewer` | SQL (`.sql`, PostgreSQL-oriented) |

Some of these prompts ask to run builds, tests, linters or database queries. The reviewer can't: it may only read files and run `git diff`, `git log`, `git show` and `git grep`, and is told to skip such steps.

### Automatic choice

Check **auto** in the settings (`"agents": ["auto"]`) to let deez-review pick reviewers for each review from the files it changes: every language with at least 10% of the changed lines gets its reviewer (at most three, most changed first; vendored and generated files don't count). Several are combined with your "Several agents" setting. If no language matches (only docs or configs), the built-in reviewer runs. The review header shows what was picked, e.g. `auto: ecc-go-reviewer + ecc-database-reviewer`.

### Several agents

Check several agents in the settings (`s`, "Agents", `enter`, then `space` on each) or for one review in the new review form ("Advanced settings") and choose how they work together ("Several agents", `multi_agent`):

- `merge`: one reviewer follows all of their instructions; one run, one report.
- `parallel`: each agent reviews on its own at the same time; the report has a section per agent. If one fails, its section shows the error. The first follow-up question starts a new session that knows the whole report.

## Development

```sh
make check   # gofmt, go vet, staticcheck (if installed), tests with -race
make build   # bin/deez-review
make cross   # release binaries for darwin/linux × amd64/arm64 into dist/
```

Releases are built by GoReleaser when a `v*` tag is pushed.

## License

MIT
