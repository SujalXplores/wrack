package source

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SujalXplores/wrack/internal/snapshot"
)

// Ports records TCP listeners owned by the current user. Values hold the
// command name, not the PID, so restarting a dev server is not a change.
type Ports struct{}

func (Ports) Name() string { return "ports" }

func (Ports) Available(env *Env) error {
	if env.GOOS == "linux" && env.has("ss") {
		return nil
	}
	return needBinary(env, "lsof")
}

type listener struct {
	port, addr, command string
	pid, ppid           int
}

func (Ports) Collect(ctx context.Context, env *Env) ([]snapshot.Item, error) {
	var ls []listener
	if env.GOOS == "linux" && env.has("ss") {
		out, err := env.run(ctx, "ss", "-Htlnp")
		if err != nil {
			return nil, err
		}
		ls = parseSS(out)
		for i := range ls {
			ls[i].ppid = linuxPPID(ls[i].pid)
		}
	} else {
		out, err := env.run(ctx, "lsof", "+c", "0", "-nP", "-iTCP", "-sTCP:LISTEN", "-FpcRn", "-a", "-u", strconv.Itoa(env.UID))
		// lsof exits 1 when nothing matches.
		if err != nil && len(out) > 0 {
			return nil, err
		}
		ls = parseLsof(out)
	}
	byPort := map[string]listener{}
	for _, l := range ls {
		if _, dup := byPort[l.port]; !dup {
			byPort[l.port] = l
		}
	}
	var items []snapshot.Item
	for port, l := range byPort {
		it := snapshot.Item{
			Key:   "tcp/" + port,
			Value: l.command,
			Attrs: map[string]string{"pid": strconv.Itoa(l.pid), "ppid": strconv.Itoa(l.ppid), "addr": l.addr},
		}
		if l.ppid == 1 {
			it.Attrs["detached"] = "true"
		}
		items = append(items, it)
	}
	sort.Slice(items, func(a, b int) bool { return portNum(items[a].Key) < portNum(items[b].Key) })
	return items, nil
}

func portNum(key string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(key, "tcp/"))
	return n
}

func splitPort(addr string) (host, port string) {
	i := strings.LastIndex(addr, ":")
	if i < 0 {
		return addr, ""
	}
	return addr[:i], addr[i+1:]
}

func parseLsof(out []byte) []listener {
	var ls []listener
	var pid, ppid int
	var cmd string
	for _, l := range lines(out) {
		if len(l) < 2 {
			continue
		}
		v := l[1:]
		switch l[0] {
		case 'p':
			pid, _ = strconv.Atoi(v)
			ppid, cmd = 0, ""
		case 'c':
			cmd = v
		case 'R':
			ppid, _ = strconv.Atoi(v)
		case 'n':
			_, port := splitPort(v)
			if port != "" {
				ls = append(ls, listener{port: port, addr: v, command: cmd, pid: pid, ppid: ppid})
			}
		}
	}
	return ls
}

var ssUser = regexp.MustCompile(`\("([^"]+)",pid=(\d+)`)

// parseSS keeps only sockets that list a process. Without root, ss shows
// process details for your own sockets only, which is exactly the scope
// wrack wants.
func parseSS(out []byte) []listener {
	var ls []listener
	for _, l := range lines(out) {
		m := ssUser.FindStringSubmatch(l)
		f := strings.Fields(l)
		if m == nil || len(f) < 4 {
			continue
		}
		_, port := splitPort(f[3])
		pid, _ := strconv.Atoi(m[2])
		ls = append(ls, listener{port: port, addr: f[3], command: m[1], pid: pid})
	}
	return ls
}

func linuxPPID(pid int) int {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0
	}
	s := string(b)
	// The command name sits in parentheses and may contain spaces.
	i := strings.LastIndex(s, ")")
	if i < 0 {
		return 0
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(f[1])
	return n
}

func (Ports) Describe(_ *Env, it snapshot.Item) string {
	s := fmt.Sprintf(":%s %s (pid %s)", strings.TrimPrefix(it.Key, "tcp/"), it.Value, it.Attr("pid"))
	if it.Attr("detached") == "true" {
		s += "  detached"
	}
	return s
}

func (Ports) Undo(env *Env, c snapshot.Change) *Action {
	port := strings.TrimPrefix(c.Key, "tcp/")
	if c.Kind != snapshot.Added {
		return manual("ports", c, "listener on :"+port+" "+string(c.Kind), "wrack can't restart processes; start it again yourself")
	}
	pid, _ := strconv.Atoi(c.After.Attr("pid"))
	name := c.After.Value
	return &Action{
		Source: "ports", Change: &c, Phase: PhaseStop,
		Summary: fmt.Sprintf("stop %s on :%s", name, port),
		Command: fmt.Sprintf("kill %d", pid),
		Apply: func(ctx context.Context) error {
			return stopProcess(ctx, env, pid, name, env.ForceKill)
		},
	}
}

var errStillRunning = errors.New("still running after SIGTERM, rerun with --force to send SIGKILL")

// stopProcess checks the PID still belongs to the same program before
// signalling, so a recycled PID never gets killed by mistake.
func stopProcess(ctx context.Context, env *Env, pid int, name string, force bool) error {
	if pid <= 1 {
		return fmt.Errorf("refusing to signal pid %d", pid)
	}
	out, err := env.run(ctx, "ps", "-o", "comm=", "-p", strconv.Itoa(pid))
	if err != nil {
		return errors.New("already exited")
	}
	if !sameProgram(strings.TrimSpace(string(out)), name) {
		return fmt.Errorf("pid %d is now %q, not %q; leaving it alone", pid, strings.TrimSpace(string(out)), name)
	}
	if err := terminate(pid); err != nil {
		return err
	}
	for i := 0; i < 25; i++ {
		if !alive(pid) {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !force {
		return errStillRunning
	}
	return kill(pid)
}

// sameProgram tolerates the truncation ps and lsof apply to command names.
func sameProgram(a, b string) bool {
	a, b = filepath.Base(a), filepath.Base(b)
	if a == "" || b == "" {
		return false
	}
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}
