package config

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseAllowlist(t *testing.T) {
	in := `
# top comment
download.cypress.io
*.example.com  # trailing comment
   foo.bar

# blank lines and indentation are fine
`
	a, err := parseAllowlist(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Exact) != 2 || a.Exact[0] != "download.cypress.io" || a.Exact[1] != "foo.bar" {
		t.Errorf("Exact = %v", a.Exact)
	}
	if len(a.Wildcards) != 1 || a.Wildcards[0] != "example.com" {
		t.Errorf("Wildcards = %v", a.Wildcards)
	}
}

// Windows editors (PowerShell 5.1's `>>`, Notepad's "Unicode") write
// the file with a BOM. The parser must transparently decode it,
// otherwise the entries are silently dropped on a Windows host.
func TestParseAllowlist_BOMs(t *testing.T) {
	cases := []struct {
		name  string
		bytes []byte
	}{
		{
			name:  "utf-8-bom",
			bytes: append([]byte{0xEF, 0xBB, 0xBF}, []byte("telemetry.vercel.com\n*.example.com\n")...),
		},
		{
			name:  "utf-16-le-bom",
			bytes: utf16LE(true, "telemetry.vercel.com\n*.example.com\n"),
		},
		{
			name:  "utf-16-be-bom",
			bytes: utf16BE(true, "telemetry.vercel.com\n*.example.com\n"),
		},
		{
			name:  "no-bom-utf8",
			bytes: []byte("telemetry.vercel.com\n*.example.com\n"),
		},
		{
			name:  "crlf-line-endings",
			bytes: []byte("telemetry.vercel.com\r\n*.example.com\r\n"),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, err := parseAllowlist(bytes.NewReader(tc.bytes))
			if err != nil {
				t.Fatal(err)
			}
			if len(a.Exact) != 1 || a.Exact[0] != "telemetry.vercel.com" {
				t.Errorf("Exact = %v", a.Exact)
			}
			if len(a.Wildcards) != 1 || a.Wildcards[0] != "example.com" {
				t.Errorf("Wildcards = %v", a.Wildcards)
			}
		})
	}
}

func TestParseAllowlist_InvalidUTF8(t *testing.T) {
	// Plain invalid UTF-8 with no BOM should fail loudly rather than
	// silently dropping entries.
	_, err := parseAllowlist(bytes.NewReader([]byte{0xC3, 0x28, 0x0A}))
	if err == nil {
		t.Fatal("expected error for invalid UTF-8 without BOM")
	}
}

func utf16LE(bom bool, s string) []byte {
	var out bytes.Buffer
	if bom {
		out.Write([]byte{0xFF, 0xFE})
	}
	for _, r := range s {
		if r < 0x10000 {
			out.WriteByte(byte(r))
			out.WriteByte(byte(r >> 8))
		}
	}
	return out.Bytes()
}

func utf16BE(bom bool, s string) []byte {
	var out bytes.Buffer
	if bom {
		out.Write([]byte{0xFE, 0xFF})
	}
	for _, r := range s {
		if r < 0x10000 {
			out.WriteByte(byte(r >> 8))
			out.WriteByte(byte(r))
		}
	}
	return out.Bytes()
}
