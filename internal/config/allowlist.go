// Package config parses packjail's project-local configuration files.
package config

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Allowlist is the parsed form of a .packjail-allow file.
//
// Each entry is either:
//   - an exact hostname ("download.cypress.io")
//   - a wildcard prefix ("*.cypress.io") — matches one or more labels
//     to the left, never the bare suffix
type Allowlist struct {
	Exact     []string
	Wildcards []string // stored without the leading "*."
}

// LoadAllowlist reads .packjail-allow at the given path. A missing
// file is not an error; it returns an empty Allowlist.
func LoadAllowlist(path string) (*Allowlist, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &Allowlist{}, nil
		}
		return nil, err
	}
	defer f.Close()
	return parseAllowlist(f)
}

func parseAllowlist(r io.Reader) (*Allowlist, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	text, err := decodeText(raw)
	if err != nil {
		return nil, err
	}
	a := &Allowlist{}
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if line == "" {
			continue
		}
		line = strings.ToLower(line)
		if strings.HasPrefix(line, "*.") {
			suffix := line[2:]
			if suffix == "" {
				continue
			}
			a.Wildcards = append(a.Wildcards, suffix)
		} else {
			a.Exact = append(a.Exact, line)
		}
	}
	return a, sc.Err()
}

// decodeText normalizes editor-produced text files into UTF-8. Windows
// PowerShell 5.1's `>>` writes UTF-16 LE with BOM; PowerShell 7's
// Out-File writes UTF-8 with BOM by default. Both look fine to `type`
// and to the eye, but a byte-level scanner sees garbage and silently
// drops every line — which previously caused .packjail-allow
// entries to be ignored without any error.
func decodeText(b []byte) (string, error) {
	switch {
	case len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF:
		return decodeUTF16(b[2:], binaryBigEndian)
	case len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE:
		return decodeUTF16(b[2:], binaryLittleEndian)
	case len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF:
		b = b[3:]
	}
	if !utf8.Valid(b) {
		return "", errors.New("file is not valid UTF-8 (and has no BOM); save it as UTF-8 or UTF-16")
	}
	return string(b), nil
}

type byteOrder int

const (
	binaryLittleEndian byteOrder = iota
	binaryBigEndian
)

func decodeUTF16(b []byte, order byteOrder) (string, error) {
	if len(b)%2 != 0 {
		return "", errors.New("UTF-16 input has odd byte length")
	}
	u16 := make([]uint16, len(b)/2)
	for i := 0; i < len(u16); i++ {
		hi, lo := b[2*i], b[2*i+1]
		if order == binaryBigEndian {
			u16[i] = uint16(hi)<<8 | uint16(lo)
		} else {
			u16[i] = uint16(lo)<<8 | uint16(hi)
		}
	}
	runes := utf16.Decode(u16)
	var sb bytes.Buffer
	sb.Grow(len(runes))
	for _, r := range runes {
		sb.WriteRune(r)
	}
	return sb.String(), nil
}
