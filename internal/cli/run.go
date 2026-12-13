package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/SujalXplores/wrack/internal/snapshot"
)

func (a *App) cmdRun(ctx context.Context, args []string) error {
	fs := a.flags("run", "[-l label] [--no-report] -- <command> [args...]")
	label := fs.String("label", "", "label for the snapshot (default: the command name)")
	fs.StringVar(label, "l", "", "short for --label")
	noReport := fs.Bool("no-report", false, "only take the snapshots, print nothing afterwards")
	// The flag package stops at the first non-flag argument or "--", which is
	// exactly where the wrapped command starts.
	if err := fs.Parse(args); err != nil {
		return err
	}
	argv := fs.Args()
	if len(argv) == 0 {
		fs.Usage()
		return errUsage
	}
	if _, err := exec.LookPath(argv[0]); err != nil {
		return err
	}
	if *label == "" {
		*label = filepath.Base(argv[0])
	}

	before := a.collect(ctx, *label, nil)
	if err := a.store().Save(before); err != nil {
		return err
	}
	fmt.Fprintf(a.Stderr, "wrack: saved %s, running %s\n", before.ID, argv[0])

	code, runErr := a.runChild(argv)

	after := a.collect(ctx, *label+"-after", nil)
	if err := a.store().Save(after); err != nil {
		return err
	}
	if !*noReport {
		changes, skipped := snapshot.Diff(before, after)
		fmt.Fprintln(a.Stderr)
		a.printReport(a.Stderr, before, &snapshot.Snapshot{}, changes, skipped, renderOpts{color: a.ColorErr}, *label)
	}
	if runErr != nil {
		return runErr
	}
	if code != 0 {
		return exitCode(code)
	}
	return nil
}

// runChild runs the wrapped command attached to this terminal. Ctrl-C already
// reaches the child through the terminal, so wrack only ignores it to stay
// alive for the second snapshot. SIGTERM and SIGHUP are passed on.
func (a *App) runChild(argv []string) (int, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = a.Stdin, a.Stdout, a.Stderr
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	done := make(chan struct{})
	go func() {
		for {
			select {
			case s := <-sigs:
				if s != os.Interrupt {
					_ = cmd.Process.Signal(s)
				}
			case <-done:
				return
			}
		}
	}()
	err := cmd.Wait()
	close(done)
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if code := exit.ExitCode(); code >= 0 {
			return code, nil
		}
		return 128 + int(syscall.SIGINT), nil
	}
	return 0, err
}
