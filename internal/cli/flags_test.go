package cli

import (
	"reflect"
	"testing"
	"time"

	"github.com/Icex0/packjail/internal/driver"
)

func TestParse(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want Invocation
	}{
		{
			name: "version",
			args: []string{"--version"},
			want: Invocation{ShowVersion: true, Argv: []string{}},
		},
		{
			name: "passthrough",
			args: []string{"npm", "ci"},
			want: Invocation{Argv: []string{"npm", "ci"}},
		},
		{
			name: "flags then command",
			args: []string{"--verbose", "--allow", "x.io", "npm", "install", "lodash"},
			want: Invocation{
				Verbose:    true,
				AllowHosts: []string{"x.io"},
				Argv:       []string{"npm", "install", "lodash"},
			},
		},
		{
			name: "allow= form",
			args: []string{"--allow=foo.bar", "npm", "ci"},
			want: Invocation{
				AllowHosts: []string{"foo.bar"},
				Argv:       []string{"npm", "ci"},
			},
		},
		{
			name: "double dash terminator",
			args: []string{"--verbose", "--", "npm", "--version"},
			want: Invocation{
				Verbose: true,
				Argv:    []string{"npm", "--version"},
			},
		},
		{
			name: "allow-registry-auth",
			args: []string{"--allow-registry-auth", "npm", "ci"},
			want: Invocation{
				AllowRegistryAuth: true,
				Argv:              []string{"npm", "ci"},
			},
		},
		{
			name: "timeout",
			args: []string{"--timeout", "10m", "npm", "ci"},
			want: Invocation{
				Timeout: 10 * time.Minute,
				Argv:    []string{"npm", "ci"},
			},
		},
		{
			name: "minimum package age",
			args: []string{"--min-package-age=24h", "npm", "ci"},
			want: Invocation{
				MinimumPackageAge:    24 * time.Hour,
				MinimumPackageAgeSet: true,
				Argv:                 []string{"npm", "ci"},
			},
		},
		{
			name: "zero minimum package age",
			args: []string{"--min-package-age", "0", "npm", "ci"},
			want: Invocation{
				MinimumPackageAge:    0,
				MinimumPackageAgeSet: true,
				Argv:                 []string{"npm", "ci"},
			},
		},
		{
			name: "skip minimum package age",
			args: []string{"--skip-min-package-age", "npm", "ci"},
			want: Invocation{
				SkipMinimumAge: true,
				Argv:           []string{"npm", "ci"},
			},
		},
		{
			name: "insecure network opt-in",
			args: []string{"--allow-insecure-network", "npm", "ci"},
			want: Invocation{
				AllowInsecureNetwork: true,
				Argv:                 []string{"npm", "ci"},
			},
		},
		{
			name: "legacy insecure linux network opt-in",
			args: []string{"--allow-insecure-linux-network", "npm", "ci"},
			want: Invocation{
				AllowInsecureNetwork: true,
				Argv:                 []string{"npm", "ci"},
			},
		},
		{
			name: "container backend",
			args: []string{"--backend=container", "npm", "ci"},
			want: Invocation{
				Backend: driver.BackendContainer,
				Argv:    []string{"npm", "ci"},
			},
		},
		{
			name: "host backend",
			args: []string{"--backend", "host", "npm", "ci"},
			want: Invocation{
				Backend: driver.BackendHost,
				Argv:    []string{"npm", "ci"},
			},
		},
		{
			name: "runtime run command",
			args: []string{"run", "bun", "test"},
			want: Invocation{
				Backend:        driver.BackendContainer,
				RuntimeCommand: true,
				Argv:           []string{"bun", "test"},
			},
		},
		{
			name: "runtime dev command",
			args: []string{"dev", "--port", "3000", "bun", "run", "dev"},
			want: Invocation{
				Backend:        driver.BackendContainer,
				PortMappings:   []string{"3000:3000"},
				RuntimeCommand: true,
				Argv:           []string{"bun", "run", "dev"},
			},
		},
		{
			name: "runtime dev explicit port pair",
			args: []string{"dev", "--port=5173:3000", "npm", "run", "dev"},
			want: Invocation{
				Backend:        driver.BackendContainer,
				PortMappings:   []string{"5173:3000"},
				RuntimeCommand: true,
				Argv:           []string{"npm", "run", "dev"},
			},
		},
		{
			name: "runtime shell command",
			args: []string{"shell"},
			want: Invocation{
				Backend:        driver.BackendContainer,
				RuntimeCommand: true,
				Argv:           []string{"bash"},
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Parse(c.args)
			if err != nil {
				t.Fatal(err)
			}
			if err := normalizeRuntimeCommand(&got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("Parse(%v) =\n %+v\nwant\n %+v", c.args, got, c.want)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	if _, err := Parse([]string{"--allow"}); err == nil {
		t.Error("expected error for --allow with no value")
	}
	if _, err := Parse([]string{"--timeout"}); err == nil {
		t.Error("expected error for --timeout with no value")
	}
	if _, err := Parse([]string{"--timeout=0"}); err == nil {
		t.Error("expected error for non-positive timeout")
	}
	if _, err := Parse([]string{"--min-package-age=-1h"}); err == nil {
		t.Error("expected error for negative minimum package age")
	}
	if _, err := Parse([]string{"--bogus"}); err == nil {
		t.Error("expected error for unknown flag")
	}
	if _, err := Parse([]string{"--backend=bogus"}); err == nil {
		t.Error("expected error for unknown backend")
	}
	for _, args := range [][]string{
		{"dev", "bun", "run", "dev"},
		{"dev", "--port", "bogus", "bun", "run", "dev"},
		{"run"},
	} {
		inv, err := Parse(args)
		if err != nil {
			t.Fatal(err)
		}
		if err := normalizeRuntimeCommand(&inv); err == nil {
			t.Errorf("expected runtime command error for %v", args)
		}
	}
}
