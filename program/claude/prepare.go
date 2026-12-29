package claude

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Prepare answers Claude Code's first-run questions for an agent, where nobody sits at the terminal:
// the theme, and whether the agent's own work folder may be trusted. What is there already stays.
func (Program) Prepare(home, workdir string) error {
	path := filepath.Join(home, ".claude.json")
	conf := map[string]any{}
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(b) > 0 {
		if err := json.Unmarshal(b, &conf); err != nil {
			return err
		}
	}
	projects, _ := conf["projects"].(map[string]any)
	if projects == nil {
		projects = map[string]any{}
	}
	work, _ := projects[workdir].(map[string]any)
	if work == nil {
		work = map[string]any{}
	}
	if conf["hasCompletedOnboarding"] == true && work["hasTrustDialogAccepted"] == true {
		return nil
	}
	conf["hasCompletedOnboarding"], work["hasTrustDialogAccepted"] = true, true
	projects[workdir], conf["projects"] = work, projects
	if b, err = json.MarshalIndent(conf, "", "  "); err != nil {
		return err
	}
	f, err := os.CreateTemp(home, ".claude.json-*") // 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Trust answers "Trust this folder?" for one more folder of the agent's. Claude Code asks for every git repo,
// also in a folder that is trusted, with "No, exit" chosen.
func (Program) Trust(dir string) []string {
	return []string{"sh", "-c", `f="$HOME/.claude.json"
umask 077
[ -s "$f" ] || echo '{}' >"$f"
jq -e --arg d "$1" '.projects[$d].hasTrustDialogAccepted == true' "$f" >/dev/null 2>&1 && exit 0
t=$(mktemp "$f-XXXXXX") && jq --arg d "$1" '.projects[$d].hasTrustDialogAccepted = true' "$f" >"$t" && mv "$t" "$f" && exit 0
rm -f "$t"
exit 1`, "sh", dir}
}
