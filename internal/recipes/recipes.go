// Package recipes is a catalog of tested reminders, ready to add to a config.
package recipes

import (
	"slices"
	"strings"

	"motdy/internal/config"
)

// Recipe is a named reminder with a description.
type Recipe struct {
	Name        string
	Description string
	Reminder    config.Reminder
}

// The checks print nothing or 0 when all is well, and fail loudly when the
// tool they rely on does. They are the kind of thing cron and systemd timers
// run with a short PATH, so each starts by asking whether its tool exists.
var catalog = []Recipe{
	{
		Name:        "reboot-required",
		Description: "A reboot is pending after updates (needs-restarting, or Debian's marker file)",
		Reminder: config.Reminder{
			Text:    "Reboot needed",
			Command: "sudo reboot",
			Check: trim(`
if [ -e "${REBOOT_REQUIRED_FILE:-/var/run/reboot-required}" ]; then echo "reboot needed"; exit 0; fi
command -v needs-restarting >/dev/null || exit 0
needs-restarting -r >/dev/null 2>&1; status=$?
[ "$status" -le 1 ] || exit "$status"
[ "$status" -eq 0 ] && echo 0 || echo "reboot needed"
`),
		},
	},
	{
		Name:        "security-updates",
		Description: "Security updates are waiting (dnf or apt)",
		Reminder: config.Reminder{
			Text:    "Security updates",
			Command: "sudo dnf upgrade --security",
			Check: trim(`
if command -v dnf >/dev/null; then
  out=$(dnf -q updateinfo list --security) || exit
  printf '%s\n' "$out" | awk '$2 == "security"' | wc -l
elif command -v apt-get >/dev/null; then
  out=$(apt-get -s upgrade) || exit
  printf '%s\n' "$out" | grep -c '^Inst .*-security' || true
fi
`),
		},
	},
	{
		Name:        "failed-units",
		Description: "systemd units, system or user, that have failed",
		Reminder: config.Reminder{
			Text:    "Failed systemd units",
			Command: "systemctl --failed; systemctl --user --failed",
			Check: trim(`
command -v systemctl >/dev/null || exit 0
{ systemctl --failed --no-legend; systemctl --user --failed --no-legend; } 2>/dev/null | grep -c . || true
`),
		},
	},
	{
		Name:        "disk-full",
		Description: "The root filesystem is 90% full or more (Linux)",
		Reminder: config.Reminder{
			Text:    "Disk almost full",
			Command: "du -xh / --max-depth=2 2>/dev/null | sort -h | tail",
			Check: trim(`
used=$(df --output=pcent / | tail -n 1 | tr -dc '0-9')
[ -n "$used" ] || exit 1
if [ "$used" -ge 90 ]; then echo "${used}% full"; else echo 0; fi
`),
		},
	},
	{
		Name:        "mise-outdated",
		Description: "Tools managed by mise that have newer versions",
		Reminder: config.Reminder{
			Text:    "Outdated mise tools",
			Command: "mise upgrade",
			Check: trim(`
command -v mise >/dev/null || exit 0
mise outdated --no-header 2>/dev/null | grep -c . || true
`),
		},
	},
	{
		Name:        "git-unpushed",
		Description: "Git repositories under ~/Development (or $MOTDY_GIT_DIR) with commits that are not on their upstream branch",
		Reminder: config.Reminder{
			Text:    "Git commits not pushed",
			Command: "git log @{u}..",
			Check: trim(`
dir=${MOTDY_GIT_DIR:-$HOME/Development}
[ -d "$dir" ] || { echo 0; exit 0; }
find "$dir" -maxdepth 4 -name .git -prune | while IFS= read -r gitdir; do
  repo=$(dirname "$gitdir")
  ahead=$(git -C "$repo" rev-list --count '@{u}..HEAD' 2>/dev/null || echo 0)
  if [ "${ahead:-0}" -gt 0 ]; then echo x; fi
done | grep -c . || true
`),
		},
	},
}

// trim drops the blank lines around a script, so that it reads well in a
// config file.
func trim(script string) string { return strings.Trim(script, "\n") + "\n" }

// All returns the recipes sorted by name. The caller may change the result.
func All() []Recipe {
	all := slices.Clone(catalog)
	slices.SortFunc(all, func(a, b Recipe) int { return strings.Compare(a.Name, b.Name) })
	return all
}

// Get finds a recipe by name.
func Get(name string) (Recipe, bool) {
	for _, r := range catalog {
		if r.Name == name {
			return r, true
		}
	}
	return Recipe{}, false
}
