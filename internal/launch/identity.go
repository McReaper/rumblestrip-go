package launch

import (
	"encoding/json"
	"path/filepath"
)

type toolCall struct {
	Tool  string                     `json:"tool_name"`
	Input map[string]json.RawMessage `json:"tool_input"`
}

// WHY: the agent's gh and git act as the App. In an interactive session,
// Claude Code reads its env file before the session's start hook writes
// it, and never again, so a line there leaves them the owner's. The hook
// before each command hands Claude Code the command it runs instead: the
// App's environment first, then the agent's command, every other field as
// the agent gave it. Claude Code still judges that command by the deny
// rules. rumblestrip setup runs as it is: it acts as the user.
func (l *Launcher) asTheApp(h *hookCall) int {
	var c toolCall
	if err := json.Unmarshal(h.input, &c); err != nil {
		return l.refuse(h, "the hook's input can't be read: "+err.Error())
	}
	if c.Tool != "Bash" || h.setupOnly() {
		return 0
	}
	var command string
	if err := json.Unmarshal(c.Input["command"], &command); err != nil {
		return l.refuse(h, "the command can't be read: "+err.Error())
	}
	prefixed, err := json.Marshal(l.appEnv() + "; " + command)
	if err != nil {
		return l.refuse(h, "the command can't be written: "+err.Error())
	}
	c.Input["command"] = prefixed
	out, err := json.Marshal(map[string]any{"hookSpecificOutput": map[string]any{"hookEventName": "PreToolUse", "updatedInput": c.Input}})
	if err != nil {
		return l.refuse(h, "the command can't be written: "+err.Error())
	}
	l.say(l.IO.Out, string(out))
	return 0
}

// WHY: app env prints the App's token, for this repository alone, and its
// bot as git's author. With none to be had, GH_TOKEN holds a token that
// works nowhere, never the owner's account, and the hooks refuse, saying
// why.
func (l *Launcher) appEnv() string {
	return `eval "$("` + filepath.ToSlash(l.Self) + `" app env 2>/dev/null || echo export GH_TOKEN=rumblestrip-no-app-token GITHUB_TOKEN=rumblestrip-no-app-token)"`
}
