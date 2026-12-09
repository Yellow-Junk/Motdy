# Motdy

Motdy is a lightweight Go application that generates a dynamic Message of the Day (MOTD) for Linux systems. All common system information — hostname, IPs, uptime, load, memory, disk, logged-in users — is gathered **natively in Go** without shelling out, and you can still extend the variable set with your own commands.

My main reason for it was to have an easy way to remind myself for certain commands I should run, since I mostly forget to update plugins, packages, etc. So I wanted something that would show me (in my face) commands I should run without me having to remember A) the command itself and B) to update things.

It's nothing special, there are probably easier and handier ways to do this but this suited my needs.

## Features

- **Built-in variables**: Hostname, IPs, OS release, kernel, uptime, load, memory, disk, logged-in users and more — all collected natively (no command-line calls, no `awk`/`grep`/`free`/`df` pipelines). Run `motdy -list` to see them all.
- **Lazy evaluation**: built-ins are only resolved when your template actually references them, so e.g. the public IP is not fetched unless used.
- **Reminders**: updates and chores listed only when they need doing.
- **Live mode**: slow checks run in the background; opening a shell takes milliseconds and shows current values.
- **Extensible**: map any shell command's output to a template variable via `commands`, `weekday_commands` and `dynamic_commands`.
- **Templating engine**: Go's `text/template` with the full [Sprig](https://masterminds.github.io/sprig/) function set plus ANSI color helpers.
- **Colors**: style output easily with `{{ red .Var }}`, `{{ bold .Var }}`, `{{ color "bold,cyan" .Var }}`, etc. Respects `NO_COLOR`.
- **Built-in themes**: eleven ready-made templates (`default`, `brutalist`, `clean`, `cyberpunk`, `fresh`, `military`, `minimal`, `monkeypark`, `onepiece`, `retro`, `sunset`) selectable right from the config — no file copying needed.
- **Config in your favorite format**: JSON, YAML or TOML, selected by file extension.
- **Fast**: built-ins don't spawn processes; the compiled binary is statically linked.

## Installation & Compilation

```bash
./build.sh            # produces ./motdy (static binary with version info)
```

or manually:

```bash
CGO_ENABLED=0 go build -o motdy ./cmd/motdy
```

Motdy includes a built-in installer that copies the binary, writes a default
config and template, and sets up how motdy runs:

```bash
./motdy install                      # asks how motdy should run
./motdy -mode live -theme onepiece -interval 30m install
```

Flags go before the command. By default, the installer will:

1. Copy the binary to `~/.local/bin/motdy`
2. Create a default config at `~/.config/motdy/config.yaml`
3. Create a default template at `~/.config/motdy/template.tmpl`
4. Ask how motdy should run: [live mode](#live-mode) (the default), an `@hourly` cron job, your shell startup file, both (`cron-shell`: cron updates the file and new shells print it), or neither

Without a terminal (no input), it takes the default, live mode.

`-theme` selects a [built-in template](#built-in-templates), also in an existing
YAML config. `-interval` sets how often live mode refreshes: minutes that divide
an hour (`1m` to `30m`), or `1h`, `2h`, `3h`, `4h`, `6h`, `8h`, `12h`.
Reinstalling without it keeps your setting. `-install-bin`, `-install-config`
and `-install-template` change where things go.

### Uninstall

```bash
motdy uninstall           # asks first; -force skips the question
motdy -purge uninstall    # also removes config, template and "done" records
```

This removes the refresh timer and service, motdy's shell entries and cron jobs,
saved results and the binary. Lines and cron jobs you wrote yourself are left in
place and pointed out. A cron job from motdy 0.3.0 carries no marker, so you are
shown it and asked (default: keep). A file at the binary path that is not a motdy
build is never deleted. Pass the same `-install-*` flags you installed with.

Upgrading from 0.3.0: existing JSON configs and templates keep working. Re-running
the installer writes the new `config.yaml` and `template.tmpl` and repoints the
cron job at them, so copy over any customisations from `config.json` first.

Release binaries are built for Linux and macOS. Most built-in system variables
read `/proc` and are only filled in on Linux.

Alternatively, move the `motdy` binary to a suitable location in your PATH:

```bash
sudo mv motdy /usr/local/bin/
```

## Configuration

The application searches for its configuration file in the following order:

1. Path specified by the `MOTDY_CONFIG` environment variable (if set).
2. The first existing file `config.yaml`, `config.yml`, `config.json` or `config.toml` in `~/.config/motdy/`.
3. The first existing file `config.yaml`, `config.yml`, `config.json` or `config.toml` in `/etc/motdy/`.

The format is selected by file extension — `.json`, `.yaml`/`.yml` and `.toml` are all supported with the same schema.

### Config file

```yaml
template: ~/.config/motdy/template.tmpl   # path to the Go template
output: ~/.motdy.txt                      # output file, or "-" for stdout
colors: true                              # optional; NO_COLOR env also disables
command_timeout: 5s                       # optional; max runtime per custom command ("0" disables)
cache_ttl: 5m                             # optional; serve rendered MOTD from cache ("0"/omitted disables)
cache_file: ~/.cache/motdy/motd           # optional; cache location

variables:                                # optional static template variables
  Greeting: "Welcome back!"

commands:                                 # custom shell commands -> variables
  Motivation: "fortune 2>/dev/null || echo 'Make something great today.'"

dynamic_commands:                         # pick a command by switch value
  UpdatesAvailable:
    switch_var: DistroID                  # may reference any built-in variable
    cases:
      fedora: "dnf check-update -q | grep -vc '^$' || true"
      ubuntu: "apt-get -s upgrade 2>/dev/null | grep -P '^\\d+ upgraded' || echo '0'"
    default: "echo 'Unknown distro'"

weekday_commands:                         # only run on the given weekday
  Wednesday:
    DailyTask: "echo 'Remember to update Neovim plugins!'"
    UpdateCommand: "echo 'nvim --headless \"+Lazy! sync\" +qa'"
```

- **`template`**: path to your MOTD template file (`~` and env vars are expanded) — or the name of a [built-in template](#built-in-templates) such as `minimal`, `retro` or `cyberpunk`.
- **`output`**: path where the rendered MOTD is written (usually `/etc/motd`), or `-` for stdout.
- **`colors`**: (optional) set to `false` to disable ANSI styling helpers. The `NO_COLOR` environment variable and the `-no-color` flag also disable them.
- **`command_timeout`**: (optional) Go duration bounding every custom command (default `5s`, `"0"` disables). Prevents a stuck command from blocking the MOTD — important when running motdy on shell startup.
- **`cache_ttl`**: (optional) Go duration. When set, the rendered MOTD is cached and served without re-resolving anything until it expires. Ideal for per-shell usage.
- **`cache_file`**: (optional) cache location; defaults to `<user-cache-dir>/motdy/motd`. Changing the config or template invalidates it; delete it to force a refresh before TTL expiry.
- **`variables`**: (optional) static key-value pairs exposed to the template.
- **`commands`**: key-value map of variable name → shell command, executed via `sh -c` (pipes etc. work). Commands run **in parallel** and each is bounded by `command_timeout`. A command here **overrides** a built-in of the same name.
- **`weekday_commands`**: (optional) map of weekday name (`Monday`, ..., Title Case) → command map. These only run on that day.
- **`dynamic_commands`**: (optional) run one of several commands based on a switch value.

Templates can shorten long values with `{{ clip 40 .Hostname }}`, which counts
characters (Sprig's `abbrev` counts bytes).

### Reminders

```yaml
reminders:
  flatpak-updates:
    text: Flatpak updates
    command: flatpak update          # shown as a hint, never run
    check: "out=$(flatpak remote-ls --updates) || exit; echo \"$out\" | grep -c . || true"
  nvim-plugins:
    text: Update Neovim plugins
    every: 14d                       # or 2w, 36h
```

Each reminder has either `check` or `every`:

- **`check`** is due while the command prints something other than `0`; the
  first line is shown. A failing command is listed as `check failed`. A
  pipeline only reports its last command's status, so capture the output first
  (`out=$(tool) || exit`) as the installed config does.
- **`every`** is due until you run `motdy done nvim-plugins`, and again after
  the interval. `done` also refreshes the MOTD file. Records are per user, in
  `~/.local/state/motdy/reminders/` (`XDG_STATE_HOME` is ignored, because cron
  would not see it).

A check run by cron is not part of your login session, so a command that works
in a terminal can be refused there (motdy prints the command's last error
line). Fedora's Flatpak remote is one case; the installed config runs that
check through `systemd-run --user` for this reason.

Due reminders are added under "To do" at the end of any template. To place them
yourself, use `{{ range reminders }}{{ .Text }} {{ .Detail }} {{ .Command }}{{ end }}`.

### Tips

A personal cheat sheet for things you tend to forget. One tip is shown per day,
the same one in every shell:

```yaml
tips:
  - text: Find the biggest files here
    command: du -ah . | sort -h | tail
  - text: Follow a service's log
    command: journalctl -fu <unit>
```

```bash
motdy tip                       # today's tip
motdy tip list                  # all tips with their ids
motdy tip known [id]            # you know it now: stop showing it (default: today's)
motdy tip add "text" "command"  # append to your YAML config, comments kept
```

The built-in themes show the tip where they show a quote, and fall back to the
quote when you have no tips. In your own templates use `{{ with tip }}{{ .Text }}
{{ .Command }}{{ end }}`, or `{{ tipLine }}` for one line (words over 60
characters are shortened). Learned tips are remembered per config under
`~/.local/state/motdy/`, and `motdy -purge uninstall` removes them. `tip add`
changes nothing but the list: it checks that the rest of the config still
reads exactly the same, and otherwise (for `tips: []`, one-line `{...}` configs,
or existing tips written as multi-line `|` blocks that end in a `#` line) it
refuses and tells you to add the tip yourself.

### Live mode

```bash
motdy refresh   # run commands, checks and the public IP lookup; save the results
motdy show      # print the MOTD from those results plus current values
motdy status    # one "name<TAB>detail" line per due reminder, for prompts
```

Install it with `motdy -install -mode live`. A systemd **user** timer
(`motdy-refresh.timer`, every 15 minutes) runs `refresh`, and new shells run
`show`; without systemd, a cron job on `-schedule` does the refreshing. Nothing
runs as root.

`show` and `status` never run a command. What they cannot know is listed rather
than hidden: a new or edited check reads "not checked yet", and results older
than a day add a "Background refresh" reminder. The public IP is only looked
up when the configured template uses it, so previewing another template with
`-template` may leave it blank. Results are kept per
configuration file in `~/.local/state/motdy/`, readable only by you.

Templates using `{{ .Time }}`, `{{ .Uptime }}` or `{{ .LoadAvg }}` are accurate
here, since those are read when the shell opens. As with cron, a timer has a
short `PATH`: use full paths for tools outside `/usr/bin`.

#### Dynamic commands

```yaml
VariableName:
  switch_cmd: "command that prints the value to match"   # or:
  switch_var: DistroID                                   # reuse an existing variable (incl. built-ins)
  cases:
    fedora: "command to run when the value is 'fedora'"
    ubuntu: "command to run when the value is 'ubuntu'"
  default: "command to run when nothing matches"          # optional
```

Only one of `switch_cmd` / `switch_var` should be given. `switch_var` accepts the name of a built-in variable (e.g. `DistroID`, `Kernel`, `Arch`) or a variable produced by `commands`.

### Built-in variables

All of these are available in templates without any configuration — `motdy -list` prints this list too:

| Variable | Example output |
| --- | --- |
| `Hostname` | `server.example.com` |
| `OSRelease` | `Fedora Linux 44 (KDE Plasma Desktop Edition)` |
| `DistroID` | `fedora` (handy for `switch_var`) |
| `Kernel` | `7.2.7-200.fc44.x86_64` |
| `Arch` | `amd64` |
| `CPUModel` | `Intel(R) Core(TM) i7-12700` |
| `CPUCores` | `16` |
| `Uptime` | `3 days, 2 hours, 15 minutes` |
| `UptimeSeconds` | `268500` |
| `BootTime` | `2026-09-27 14:03:22` |
| `Date` | `Friday, October 02, 2026` |
| `Time` | `13:30:38 CEST` |
| `Weekday` | `Friday` |
| `Timezone` | `CEST` |
| `User` | `karsten` |
| `HomeDir` | `/home/karsten` |
| `Shell` | `/bin/bash` |
| `Processes` | `412` |
| `LoggedInUsers` | `8` (login sessions, like `who \| wc -l`) |
| `LoadAvg` | `0.15 0.10 0.08` |
| `Load1` / `Load5` / `Load15` | `0.15` |
| `MemoryUsage` | `20.50% (3.20GB / 15.60GB)` |
| `MemoryPercent` / `MemoryTotal` / `MemoryUsed` | `20.50%`, `15.60GB`, `3.20GB` |
| `SwapUsage` | `4.00% (0.10GB / 2.00GB)` |
| `DiskUsage` | `45G / 223G (21%)` (root filesystem) |
| `DiskPercent` / `DiskTotal` / `DiskUsed` | `21%`, `223G`, `45G` |
| `PrivateIp` | `eth0: 192.168.1.5, wlan0: 10.0.0.4` |
| `PublicIp` | `203.0.113.7` (needs internet; override endpoint via `MOTDY_PUBLIC_IP_URL`) |
| `Nameservers` | `192.168.1.1, fd00::1` |
| `SSHClient` | `203.0.113.42` (client IP of current SSH session) |
| `RandomQuote` | `Stay positive!` |

A built-in that can't be resolved (e.g. `PublicIp` while offline) renders as an empty string and logs a warning to stderr — it never breaks the MOTD.

### Template file (`template.tmpl`)

The template uses Go `text/template` syntax — `{{ .VariableName }}` for
variables, `{{ if .Var }}...{{ end }}` for conditionals, `{{ range }}` and so
on. All [Sprig](https://masterminds.github.io/sprig/) functions are available
(`upper`, `lower`, `title`, `default`, `printf`, `date`, `quote`, ...).

Colors and text styles are one function call away:

```gotemplate
{{ red .Kernel }}                     {{! foreground color }}
{{ bgBlue "hostname" }}               {{! background color }}
{{ brightYellow .Uptime }}            {{! bright color }}
{{ bold "Disk:" }} {{ .DiskUsage }}   {{! text attribute }}
{{ color "bold,cyan" .Hostname }}     {{! combine styles }}
{{ .PrivateIp | green }}              {{! pipe form }}
```

Style functions: `black`, `red`, `green`, `yellow`, `blue`, `magenta`,
`cyan`, `white`, `gray`/`grey`, `brightRed`, `brightGreen`, `brightYellow`,
`brightBlue`, `brightMagenta`, `brightCyan`, `brightWhite`, `bgBlack` …
`bgBrightWhite`, and attributes `bold`, `dim`, `italic`, `underline`,
`blink`, `invert`, `strike`. The generic `color` function takes any
comma/space-separated combination.

Built-ins are detected from `.Name`, `$.Name` and `index . "Name"`. A key
computed at run time (`index . $key`) is not detected.

Undefined variables render as an empty string, so `{{ if .UpdateCommand }}`
cleanly hides weekday-only sections on other days.

### Built-in templates

Motdy ships several embedded themes. Select one by name in the config:

```yaml
template: cyberpunk   # see the table below for all names
```

or on the command line (`-template`) / via `MOTDY_TEMPLATE`. Preview any of
them without touching your config:

```bash
motdy -template cyberpunk -output -
```

| Name | Style |
| --- | --- |
| `default` | The classic boxed banner layout (installed as `template.tmpl`) |
| `brutalist` | Constructivist poster: red wedge, colour blocks, meters, numbered reminders; no values that go stale |
| `military` | Field briefing: hazard tape, reminders as objectives |
| `monkeypark` | Jungle canopy and a monkey; reminders at feeding time |
| `fresh` | Light and airy, thin rules, lots of space |
| `onepiece` | Fan theme: straw hat jolly roger and a bounty board |
| `minimal` | Sparse, muted, borderless — just the facts |
| `clean` | Rounded box with an aligned key/value grid, calm blue palette |
| `retro` | 80s CRT boot screen, phosphor green + amber |
| `cyberpunk` | Night city: neon skyline, reminders as contracts |
| `sunset` | Warm dusk palette, sun-over-water logo |

The template sources live in
[`internal/assets/templates/`](internal/assets/templates) — copy one to your
own file if you want to customize a theme (a path still works as `template:`,
and a file on disk always wins over a same-named built-in).

## Usage

```bash
motdy                          # generate the MOTD using the resolved config
motdy -output -                # render to stdout (great for previewing)
motdy -list                    # list built-in template variables
motdy done <name>              # record that you did a reminder
motdy refresh | show | status  # live mode
motdy -version                 # print version info
```

### Command line arguments and environment variables

| Flag | Environment Variable | Default | Description |
| --- | --- | --- | --- |
| `-config` | `MOTDY_CONFIG` | Auto-detected | Config file path (`.json`, `.yaml`/`.yml`, `.toml`). |
| `-template` | `MOTDY_TEMPLATE` | (from config) | Override the template path, or a built-in template name. |
| `-output` | `MOTDY_OUTPUT` | (from config) | Override the output path, `-` for stdout. |
| `-no-color` | `NO_COLOR` | `false` | Disable ANSI styling. |
| - | `MOTDY_COMMAND_TIMEOUT` | `5s` | Bound each custom command (`command_timeout` in config). |
| - | `MOTDY_CACHE_TTL` | disabled | Cache the rendered MOTD (`cache_ttl` in config). |
| - | `MOTDY_CACHE_FILE` | `<user-cache-dir>/motdy/motd` | Cache location (`cache_file` in config). |
| `-list` | - | `false` | List built-in template variables and exit. |
| `-install` | - | `false` | Install binary, default config and template; asks how motdy should run. |
| `-mode` | - | (ask) | Skip the install prompt: `live`, `cron`, `shell`, `cron-shell` or `none`. |
| `-install-bin` | - | `~/.local/bin/motdy` | Where to install the binary. |
| `-install-config` | - | `~/.config/motdy/config.yaml` | Where to install the default config. |
| `-install-template` | - | `~/.config/motdy/template.tmpl` | Where to install the default template. |
| `-schedule` | - | `@hourly` | Cron schedule expression. |
| `-force` | - | `false` | Overwrite existing files during installation. |
| `-version` | - | `false` | Print version information and exit. |

### Automation

Run `motdy` periodically via cron or a systemd timer to keep the MOTD fresh:

```cron
*/5 * * * * /usr/local/bin/motdy
```

Or generate it every time you open a shell:

```sh
# ~/.zshrc / ~/.bashrc
motdy -output -
```

`motdy -install` asks which you prefer (`-mode live|cron|shell|cron-shell|none` skips the
prompt), detects existing cron jobs and shell entries, and offers to remove
whichever one you didn't pick — so switching between the two is a single
re-run of the installer. `cron-shell` mode needs an absolute or `~/` `output`;
reinstall after changing it, since the shell entry names the file. Bash login shells (the macOS default for bash) only
see the entry if your profile sources `~/.bashrc`.

Every run resolves all variables fresh — there is no stale background state.
To keep shell startup fast:

- **Commands run in parallel**, so total time ≈ the slowest single item, not
  the sum. Built-ins are native Go (no subprocesses) and effectively instant.
- **`command_timeout`** (default `5s`) caps every custom command, so a hung
  command can't block your prompt — it renders `[Error running command]`.
- **`PublicIp`** has its own 3s HTTP timeout; if the network is down it
  resolves to an empty value with a stderr warning.
- **`cache_ttl`** (e.g. `5m`) serves the rendered MOTD straight from
  `~/.cache/motdy/motd` — near-instant on every shell open, refreshed at most
  once per TTL. A failed lookup never blocks output; it just warns on stderr.

## Error handling

- A failing custom command renders `[Error running command]` and logs a warning to stderr.
- A failing built-in renders an empty string and logs a warning to stderr.
- Either way, the rest of the MOTD is still generated.

## Development

[mise](https://mise.jdx.dev) provides the Go toolchain, `golangci-lint` and
`gopls` (see `mise.toml`):

```bash
mise trust && mise install   # once
mise run check               # lint, tests and all release builds
mise run build               # release-style build with version info
```

CI and release builds use the same versions. `go.mod` allows Go 1.24 or newer,
but only the version in `mise.toml` is tested.

## License

[MIT License](LICENSE)

---
