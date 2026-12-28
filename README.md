# qits-platform-access-monorepo

The `qits` command: the qits platform from your terminal. One static Go program for Linux on x86-64, WSL
too. The same program is the platform's MCP service (`qits mcp`).

- **What commands are there?** `qits --help`, and `--help` on each command. [docs/commands.md](docs/commands.md)
  lists them all with the operations they call.
- **How do I develop on the platform?** `qits help guide`.
- **How is this repository built?** [AGENTS.md](AGENTS.md).

## Install

Run the script from a checkout of this repository:

    QITS_DOMAIN=<your platform's domain> ./install.sh

It signs you in through the browser, downloads the newest release, checks it, and installs it as
`~/.local/bin/qits`. It also makes Git ask `qits` for the login of the platform's git host. It says so
when the folder is not on your `PATH`. It needs bash, curl, and jq or python3.

| Variable | Meaning |
|---|---|
| `QITS_DOMAIN` | the platform's domain; required, unless `QITS_IDP_URL` is set |
| `QITS_IDP_URL` | the address of the sign-in service, else `https://idp.qits.<domain>/idp` |
| `QITS_INSTALL_DIR` | the folder, else `~/.local/bin` |
| `QITS_CLI_VERSION` | the version, else the newest |

### Updates

`qits` updates itself. Once an hour a command starts a check in the background, which replaces the file
when there is a newer release. It never slows a command down.

    qits -V               # this version
    qits update           # update now
    qits update --check   # only look

- `QITS_AUTO_UPDATE=false` turns the automatic update off.
- Where you cannot write, `qits update` prints the `sudo install` line that finishes the update.
- Inside the platform the image decides the version, and `qits update` refuses.

**Go back to an earlier version:** the store keeps the last two, and those in use for some hours.

    QITS_CLI_VERSION=<version> ./install.sh
    echo 'export QITS_AUTO_UPDATE=false' >> ~/.bashrc

Open a new shell, and restart a running `qits session-daemon`. To go forward again, remove the line and
run `qits update`.

## Sign in

    qits login               # through the browser; paste the code that the page shows
    qits login --no-browser  # over SSH: prints the address

The session is in `~/.config/qits/t.json` (`$XDG_CONFIG_HOME`), readable for you only. A command
refreshes it when needed. `qits session-daemon` keeps it fresh all the time, which the registry logins
below need.

| To | Run once |
|---|---|
| push with Git, to `refs/heads/external/*` | `qits git-login --configure` |
| use the platform's npm, Maven, Go and Docker registries | `qits registry-login --configure --install-daemon` |
| reach the platform's private services from a workstation | `qits network-access up` |

**A new computer** reaches the private services through a link: on a connected device open Network access,
Add device, "Show a link", and open that link in the new computer's browser. Turn on the WireGuard config
it gives. A new person gets such a link with `qits users invite`. Then, for the CLI:

    # "download qits" on the page of the link; that works until about 15 minutes after the computer joined
    mkdir -p ~/.local/bin && mv ~/Downloads/qits ~/.local/bin/ && chmod +x ~/.local/bin/qits   # a folder on your PATH
    QITS_DOMAIN=<your platform's domain> qits login   # the first sign-in needs the name; later `qits login` does

- **Linux on x86-64 only.** A Mac gets the private network and the browser, but no CLI. Windows needs WSL;
  whether names resolve in WSL through a WireGuard that runs on Windows is not tested.
- **`qits network-access up`** can take over from the WireGuard connection, which may go then. It registers a
  device and takes an admin or desk role. Everybody else stays on the WireGuard config.

The help of each says which files it changes. `--dry-run` of `registry-login` shows the changes first.

**Without a person:** with `QITS_TOKEN`, or a file named by `QITS_TOKEN_FILE`, and `QITS_DOMAIN`, a
command sends that token and reads no session. That is so in the platform's own containers. An agent's
token (`qits:agent`) reads much and writes little: a 403 is then the right answer.

**Another address:** `QITS_<SERVICE>_URL` names a service's address, such as `QITS_PROJECTS_URL`.

## Use it

    qits projects list
    qits work list --project qits --status IMPLEMENTING
    qits work details --entity qits-123 -o json | jq .title
    qits release-request list --project qits

**A branch that is never released:** `qits work branch give-up --entity qits-123 --repository qits-ci-service
--reason "…"` deletes it, and the git host keeps its last commit. `qits work details` lists such branches, and
`qits worktree finish` counts them as done. `qits worktree take` makes no worktree for such a branch;
`qits worktree create qits-123 --repo qits-ci-service` does. A branch that is pushed again is open work again.

**A branch that went out inside another branch:** `qits worktree finish` counts it as done when the git host has deleted
it and the newest released version on main has all its commits, those pushed from another clone too. It needs a worktree of
the repository, and the event of the deletion, which is kept for 30 days; without them it refuses.

**An item of another project:** in a container with the checkouts of several projects, `qits worktree take nodes-33`
makes the worktrees from the checkout of the project `nodes`, beside that of `QITS_WORKTREE_CHECKOUT`. Without that
checkout it refuses and changes nothing.

- **For people** the answer is a table or a list of fields. A terminal gets a table cut to its width: long
  texts first, then the end of the times. Columns that find no room are named below it. A pipe gets all.
- **For scripts** `-o json` prints the service's answer.
- **stdout** has the answer only. All that is said about it goes to stderr.
- **A command that takes a JSON body** reads it on stdin. With nothing on stdin it sends nothing and prints
  the schema.
- **Streams** (`qits events`, `qits observe`) run until Ctrl+C. Their form `query` reads what is over.

| Exit code | Meaning |
|---|---|
| 0 | done |
| 1 | the platform refused, or cannot be reached |
| 2 | used wrongly, not signed in, or the session has ended |

Some commands have more; their help lists them.

### Completions

TAB completes commands, options and values, in bash and zsh. Put this line into `~/.bashrc` or
`~/.zshrc`, behind the one that puts `qits` on the `PATH`:

    source <(qits completions)

## The TUI

`qits tui` lets you pick a command instead of remembering it. Above are the commands, then the options
of the one you chose. The line in the middle is the command you are building. Below is its output.

| Key | Does |
|---|---|
| `↑` `↓`, `k` `j` | move |
| `⏎` | choose a command, or edit an option |
| `␛` `←` | go back, or leave the filter |
| `/` | filter the list; until `⏎` or `␛` every letter belongs to the filter |
| `⌃R` | run the command |
| `⌃C` | stop it; one that is refreshing your sign-in ends right after that |
| `PgUp` `PgDn` | scroll the output |
| `⌃P` | history: `⏎` runs a command again, `e` puts it back into the picker |
| `⌃L` | in a list of values: ask the platform again |
| `q` | quit |

Required options stand first, with a `*`. For many options, such as `--project`, the platform fills a list
to pick from. A text that is not in the list is taken too. A secret shows as dots and is remembered
nowhere. It needs a terminal of 80x24.

## Agents

- **MCP:** `https://mcp.qits.<domain>/mcp` serves the commands as tools, in the platform's private network.
  Each call runs with the token of its caller. A command that is for a person, or runs until it is
  stopped, is no tool.
- **As a skill:** `qits help skill` prints all commands as a `SKILL.md`:

      mkdir -p ~/.claude/skills/qits && qits help skill > ~/.claude/skills/qits/SKILL.md

- **Claude Code:** `qits agents claude hook work-links` makes work ids clickable, and
  `qits agents claude statusline work-items` shows the session's work items. Their help has the lines for
  `settings.json`.

## Recordings

[tapes/golden](tapes/golden) shows what each command looks like, against made-up data. A release request
shows the changed ones as moving pictures. AGENTS.md, "The tapes", says how to add one.

## Development

    go build -o qits ./cmd/qits     # for this machine
    go vet ./... && go test ./...   # needs no Docker and no platform
    scripts/test-image.sh           # builds as a release does, with Docker

Go gets the platform's modules after `qits registry-login --configure`. A release goes through a release
request only. It publishes the file `qits` and the image of the MCP service. Read [AGENTS.md](AGENTS.md)
before you change something.
