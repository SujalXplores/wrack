package cli

import (
	"context"
	"fmt"
	"strings"
)

var commandFlags = map[string][]string{
	"run":     {"--label", "--no-report"},
	"snap":    {"--label", "--quiet"},
	"report":  {"--json", "--all", "--reveal", "--exit-code", "--only"},
	"revert":  {"--pick", "--yes", "--dry-run", "--only", "--force", "--reveal"},
	"sweep":   {"--yes", "--dry-run", "--pick", "--force"},
	"list":    {"--json"},
	"prune":   {"--keep"},
	"sources": {},
}

var commandOrder = []string{"run", "snap", "report", "revert", "sweep", "list", "prune", "sources", "completion", "version", "help"}

func (a *App) cmdCompletion(_ context.Context, args []string) error {
	fs := a.flags("completion", "bash|zsh|fish")
	pos, err := parse(fs, args, 1)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		fs.Usage()
		return errUsage
	}
	switch pos[0] {
	case "bash":
		fmt.Fprint(a.Stdout, bashCompletion())
	case "zsh":
		fmt.Fprint(a.Stdout, zshCompletion())
	case "fish":
		fmt.Fprint(a.Stdout, fishCompletion())
	default:
		return fmt.Errorf("unknown shell %q (want bash, zsh or fish)", pos[0])
	}
	return nil
}

func bashCompletion() string {
	var cases strings.Builder
	for _, c := range commandOrder {
		if f, ok := commandFlags[c]; ok {
			fmt.Fprintf(&cases, "    %s) opts=%q ;;\n", c, strings.Join(f, " "))
		}
	}
	return `# bash completion for wrack. Load with: source <(wrack completion bash)
_wrack() {
  local cur cmd opts
  cur="${COMP_WORDS[COMP_CWORD]}"
  if [ "$COMP_CWORD" -eq 1 ]; then
    COMPREPLY=($(compgen -W "` + strings.Join(commandOrder, " ") + `" -- "$cur"))
    return
  fi
  cmd="${COMP_WORDS[1]}"
  case "$cmd" in
` + cases.String() + `    completion) opts="bash zsh fish" ;;
    *) opts="" ;;
  esac
  if [[ "$cur" != -* ]] && [[ "$cmd" =~ ^(report|revert|sweep)$ ]]; then
    opts="$opts latest now $(wrack list --json 2>/dev/null | sed -n 's/.*"label": "\([^"]*\)".*/\1/p' | sort -u)"
  fi
  COMPREPLY=($(compgen -W "$opts" -- "$cur"))
}
complete -F _wrack wrack
`
}

func zshCompletion() string {
	var cmds strings.Builder
	descs := map[string]string{
		"run": "snapshot, run a command, report what changed", "snap": "record machine state now",
		"report": "show what changed", "revert": "undo what changed since a snapshot",
		"sweep": "stop listeners and containers started since a snapshot", "list": "list snapshots",
		"prune": "delete old snapshots", "sources": "show what wrack can record here",
		"completion": "print a shell completion script", "version": "print the version", "help": "show help",
	}
	for _, c := range commandOrder {
		fmt.Fprintf(&cmds, "    '%s:%s'\n", c, descs[c])
	}
	var cases strings.Builder
	for _, c := range commandOrder {
		if f := commandFlags[c]; len(f) > 0 {
			fmt.Fprintf(&cases, "    %s) _values 'flag' %s ;;\n", c, quoteEach(f))
		}
	}
	return `#compdef wrack
# zsh completion for wrack. Save as _wrack somewhere on $fpath, or run:
#   wrack completion zsh > "${fpath[1]}/_wrack"
_wrack() {
  local -a commands
  commands=(
` + cmds.String() + `  )
  if (( CURRENT == 2 )); then
    _describe 'command' commands
    return
  fi
  case "$words[2]" in
` + cases.String() + `    completion) _values 'shell' bash zsh fish ;;
  esac
}
_wrack "$@"
`
}

func fishCompletion() string {
	var b strings.Builder
	b.WriteString("# fish completion for wrack. Save to ~/.config/fish/completions/wrack.fish\n")
	b.WriteString("complete -c wrack -f\n")
	for _, c := range commandOrder {
		fmt.Fprintf(&b, "complete -c wrack -n '__fish_use_subcommand' -a %s\n", c)
	}
	for _, c := range commandOrder {
		for _, f := range commandFlags[c] {
			fmt.Fprintf(&b, "complete -c wrack -n '__fish_seen_subcommand_from %s' -l %s\n", c, strings.TrimPrefix(f, "--"))
		}
	}
	b.WriteString("complete -c wrack -n '__fish_seen_subcommand_from completion' -a 'bash zsh fish'\n")
	return b.String()
}

func quoteEach(ss []string) string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = "'" + s + "'"
	}
	return strings.Join(out, " ")
}
