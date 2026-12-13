package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	"github.com/SujalXplores/wrack/internal/snapshot"
)

func (a *App) cmdSnap(ctx context.Context, args []string) error {
	fs := a.flags("snap", "[-l label] [-q]")
	label := fs.String("label", "", "name this snapshot so you can refer to it later")
	fs.StringVar(label, "l", "", "short for --label")
	quiet := fs.Bool("quiet", false, "print only the snapshot ID")
	fs.BoolVar(quiet, "q", false, "short for --quiet")
	if _, err := parse(fs, args, 0); err != nil {
		return err
	}
	snap := a.collect(ctx, *label, nil)
	if err := a.store().Save(snap); err != nil {
		return err
	}
	if *quiet {
		fmt.Fprintln(a.Stdout, snap.ID)
		return nil
	}
	ok, failed := 0, 0
	for _, st := range snap.Sources {
		switch {
		case st.OK:
			ok++
		case !st.Missing:
			failed++
		}
	}
	name := snap.ID
	if snap.Label != "" {
		name += " (" + snap.Label + ")"
	}
	fmt.Fprintf(a.Stdout, "Saved %s: %d items from %s.\n", name, len(snap.Items), plural(ok, "source", "sources"))
	if failed > 0 {
		for _, n := range sortedSources(snap) {
			if st := snap.Sources[n]; !st.OK && !st.Missing {
				fmt.Fprintf(a.Stderr, "  %s failed: %s\n", n, st.Error)
			}
		}
	}
	return nil
}

func sortedSources(s *snapshot.Snapshot) []string {
	var out []string
	for n := range s.Sources {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

type jsonRef struct {
	ID        string     `json:"id,omitempty"`
	Label     string     `json:"label,omitempty"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
	Live      bool       `json:"live,omitempty"`
}

type jsonChange struct {
	Change      snapshot.Kind `json:"change"`
	Source      string        `json:"source"`
	Key         string        `json:"key"`
	Description string        `json:"description"`
	Before      string        `json:"before,omitempty"`
	After       string        `json:"after,omitempty"`
}

type jsonReport struct {
	From    jsonRef            `json:"from"`
	To      jsonRef            `json:"to"`
	Changes []jsonChange       `json:"changes"`
	Skipped []snapshot.Skipped `json:"skipped"`
}

func ref(s *snapshot.Snapshot) jsonRef {
	if s.ID == "" {
		return jsonRef{Live: true}
	}
	t := s.CreatedAt
	return jsonRef{ID: s.ID, Label: s.Label, CreatedAt: &t}
}

func (a *App) cmdReport(ctx context.Context, args []string) error {
	fs := a.flags("report", "[from] [to] [--json] [--all] [--reveal] [--exit-code]")
	asJSON := fs.Bool("json", false, "print machine-readable JSON")
	all := fs.Bool("all", false, "list every Homebrew dependency instead of a count")
	reveal := fs.Bool("reveal", false, "show values that look like secrets instead of masking them")
	exit := fs.Bool("exit-code", false, "exit with status 3 when anything changed")
	only := fs.String("only", "", "comma-separated sources to include")
	pos, err := parse(fs, args, 2)
	if err != nil {
		return err
	}
	fromRef, toRef := "latest", "now"
	if len(pos) > 0 {
		fromRef = pos[0]
	}
	if len(pos) > 1 {
		toRef = pos[1]
	}
	if fromRef == "now" {
		return fmt.Errorf("the starting point must be a saved snapshot, not now")
	}
	from, err := a.load(ctx, fromRef, nil)
	if err != nil {
		return err
	}
	filter := splitList(*only)
	to, err := a.load(ctx, toRef, filter)
	if err != nil {
		return err
	}
	changes, skipped := snapshot.Diff(from, to)
	changes, skipped = filterChanges(changes, filter), filterSkipped(skipped, filter)
	o := renderOpts{reveal: *reveal, all: *all, color: a.ColorOut}
	if *asJSON {
		if err := a.writeJSON(a.Stdout, from, to, changes, skipped, o); err != nil {
			return err
		}
	} else {
		a.printReport(a.Stdout, from, to, changes, skipped, o, fromRef)
	}
	if *exit && len(changes) > 0 {
		return exitCode(3)
	}
	return nil
}

func (a *App) printReport(w io.Writer, from, to *snapshot.Snapshot, changes []snapshot.Change, skipped []snapshot.Skipped, o renderOpts, undoRef string) {
	p := palette{o.color}
	if len(changes) == 0 {
		fmt.Fprintf(w, "Nothing changed since %s.\n", a.refName(from))
		a.renderSkipped(w, skipped, o)
		return
	}
	span := "since " + a.refName(from)
	if to.ID != "" {
		span = "between " + a.refName(from) + " and " + a.refName(to)
	}
	fmt.Fprintf(w, "%s %s\n\n", p.bold(counts(changes)), span)
	a.renderChanges(w, reportOrder(changes), o)
	a.renderSkipped(w, skipped, o)
	if to.ID == "" {
		fmt.Fprintf(w, "\n%s\n", p.dim("Undo with: "+revertHint(undoRef)))
	}
}

func revertHint(ref string) string {
	if ref == "latest" || ref == "" {
		return "wrack revert"
	}
	return "wrack revert " + shellQuote(ref)
}

func shellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r == '-' || r == '_' || r == '.' || r == ':' || r == '/' || unicode.IsLetter(r) || unicode.IsDigit(r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (a *App) writeJSON(w io.Writer, from, to *snapshot.Snapshot, changes []snapshot.Change, skipped []snapshot.Skipped, o renderOpts) error {
	out := jsonReport{From: ref(from), To: ref(to), Changes: []jsonChange{}, Skipped: skipped}
	if out.Skipped == nil {
		out.Skipped = []snapshot.Skipped{}
	}
	for _, c := range reportOrder(changes) {
		jc := jsonChange{Change: c.Kind, Source: c.Source, Key: a.text(c.Key, o), Description: a.describe(c, o)}
		if c.Before != nil {
			jc.Before = a.text(c.Before.Value, o)
		}
		if c.After != nil {
			jc.After = a.text(c.After.Value, o)
		}
		out.Changes = append(out.Changes, jc)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func (a *App) cmdList(_ context.Context, args []string) error {
	fs := a.flags("list", "[--json]")
	asJSON := fs.Bool("json", false, "print machine-readable JSON")
	if _, err := parse(fs, args, 0); err != nil {
		return err
	}
	entries, err := a.store().List()
	if err != nil {
		return err
	}
	if *asJSON {
		type row struct {
			ID        string    `json:"id"`
			Label     string    `json:"label,omitempty"`
			CreatedAt time.Time `json:"created_at"`
			Items     int       `json:"items"`
		}
		rows := []row{}
		for _, e := range entries {
			rows = append(rows, row{e.ID, e.Label, e.CreatedAt, e.Items})
		}
		enc := json.NewEncoder(a.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(rows)
	}
	if len(entries) == 0 {
		fmt.Fprintln(a.Stdout, "No snapshots yet. Take one with: wrack snap")
		return nil
	}
	tw := tabwriter.NewWriter(a.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(tw, "ID\tLABEL\tTAKEN\tITEMS")
	for _, e := range entries {
		label := e.Label
		if label == "" {
			label = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\n", e.ID, label, ago(a.Now(), e.CreatedAt), e.Items)
	}
	return tw.Flush()
}

func (a *App) cmdPrune(_ context.Context, args []string) error {
	fs := a.flags("prune", "[--keep N]")
	keep := fs.Int("keep", 20, "how many recent snapshots to keep")
	if _, err := parse(fs, args, 0); err != nil {
		return err
	}
	removed, err := a.store().Prune(*keep)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "Removed %s.\n", plural(removed, "snapshot", "snapshots"))
	return nil
}

func (a *App) cmdSources(_ context.Context, args []string) error {
	fs := a.flags("sources", "")
	if _, err := parse(fs, args, 0); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(a.Stdout, 0, 0, 3, ' ', 0)
	for _, s := range a.Sources {
		status := "ready"
		if err := s.Available(a.Env); err != nil {
			status = "skipped: " + err.Error()
		}
		fmt.Fprintf(tw, "%s\t%s\n", s.Name(), status)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "\nSnapshots live in %s\n", a.store().Dir)
	return nil
}
