package cli

import (
	"encoding/json"
	"reflect"
	"regexp"
	"testing"
)

func TestReportPortsUseNumericOrder(t *testing.T) {
	h := newHarness(t)
	h.ports.set("tcp/22", "ssh")
	h.ports.set("tcp/443", "old proxy")
	if code := h.run(t, "snap", "-l", "before"); code != 0 {
		t.Fatalf("snap exit %d: %s", code, h.errOut)
	}

	delete(h.ports.items, "tcp/22")
	h.ports.set("tcp/443", "new proxy")
	h.ports.set("tcp/3000", "frontend")
	h.ports.set("tcp/8080", "backend")
	h.ports.set("tcp/0443", "legacy spelling")
	h.ports.set("tcp/65536", "out of range")
	h.ports.set("tcp/unknown", "legacy entry")
	h.pkgs.set("example10", "1")
	h.pkgs.set("example2", "1")

	want := []string{"tcp/22", "tcp/0443", "tcp/443", "tcp/3000", "tcp/8080", "tcp/65536", "tcp/unknown"}
	if code := h.run(t, "report", "before"); code != 0 {
		t.Fatalf("report exit %d: %s", code, h.errOut)
	}
	got := regexp.MustCompile(`tcp/[^[:space:]]+`).FindAllString(h.out.String(), -1)
	// A changed item can mention the original key again in its description.
	var keys []string
	for _, key := range got {
		if len(keys) == 0 || key != keys[len(keys)-1] {
			keys = append(keys, key)
		}
	}
	if !reflect.DeepEqual(keys, want) {
		t.Errorf("plain port keys = %v, want %v", keys, want)
	}

	if code := h.run(t, "report", "before", "--json", "--exit-code"); code != 3 {
		t.Fatalf("JSON report exit %d: %s", code, h.errOut)
	}
	var report jsonReport
	if err := json.Unmarshal(h.out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	var ports, packages, kinds []string
	for _, c := range report.Changes {
		if c.Source == "ports" {
			ports = append(ports, c.Key)
			kinds = append(kinds, string(c.Change))
		} else if c.Source == "npm" {
			packages = append(packages, c.Key)
		}
	}
	if !reflect.DeepEqual(ports, want) {
		t.Errorf("JSON port keys = %v, want %v", ports, want)
	}
	if !reflect.DeepEqual(packages, []string{"example10", "example2"}) {
		t.Errorf("non-port order changed: %v", packages)
	}
	wantKinds := []string{"removed", "added", "changed", "added", "added", "added", "added"}
	if !reflect.DeepEqual(kinds, wantKinds) {
		t.Errorf("port kinds = %v, want %v", kinds, wantKinds)
	}
}
