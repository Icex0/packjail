package shellsetup

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const beginMarker = "# >>> packjail setup >>>"
const endMarker = "# <<< packjail setup <<<"

var defaultShellFiles = []string{".bashrc", ".zshrc"}

// Setup installs conservative shell wrappers for install-like commands.
// Runtime commands are intentionally not auto-wrapped.
func Setup(home, exe string) ([]string, error) {
	if exe == "" {
		var err error
		exe, err = os.Executable()
		if err != nil {
			return nil, err
		}
	}
	exe, _ = filepath.Abs(exe)
	var updated []string
	for _, profile := range targetProfiles(home) {
		changed, err := upsertBlock(profile.path, profile.block(exe))
		if err != nil {
			return updated, err
		}
		if changed {
			updated = append(updated, profile.path)
		}
	}
	return updated, nil
}

func Teardown(home string) ([]string, error) {
	var updated []string
	for _, profile := range targetProfiles(home) {
		changed, err := removeBlock(profile.path)
		if err != nil {
			return updated, err
		}
		if changed {
			updated = append(updated, profile.path)
		}
	}
	return updated, nil
}

type profile struct {
	path  string
	block func(string) string
}

func targetProfiles(home string) []profile {
	if runtime.GOOS == "windows" {
		return []profile{
			{
				path:  filepath.Join(home, "Documents", "PowerShell", "Microsoft.PowerShell_profile.ps1"),
				block: powershellWrapperBlock,
			},
			{
				path:  filepath.Join(home, "Documents", "WindowsPowerShell", "Microsoft.PowerShell_profile.ps1"),
				block: powershellWrapperBlock,
			},
		}
	}
	var profiles []profile
	for _, name := range defaultShellFiles {
		profiles = append(profiles, profile{
			path:  filepath.Join(home, name),
			block: shWrapperBlock,
		})
	}
	return profiles
}

func shWrapperBlock(exe string) string {
	q := shellQuote(exe)
	return beginMarker + "\n" +
		"_packjail_bin=" + q + "\n" +
		`_packjail_wrap() {
  local _cmd="$1"; shift
  case "$_cmd:$1" in
    npm:install|npm:i|npm:ci|npm:add|npm:update|npm:up|npm:rebuild|npm:dedupe|\
pnpm:install|pnpm:i|pnpm:add|pnpm:update|pnpm:up|pnpm:ci|\
yarn:|yarn:install|yarn:add|yarn:upgrade|\
bun:install|bun:i|bun:add|bun:update|bun:upgrade)
      "$_packjail_bin" "$_cmd" "$@"
      ;;
    *)
      command "$_cmd" "$@"
      ;;
  esac
}
npm() { _packjail_wrap npm "$@"; }
pnpm() { _packjail_wrap pnpm "$@"; }
yarn() { _packjail_wrap yarn "$@"; }
bun() { _packjail_wrap bun "$@"; }
` + endMarker + "\n"
}

func powershellWrapperBlock(exe string) string {
	q := powershellQuote(exe)
	return beginMarker + "\n" +
		"$script:PackJailBin = " + q + "\n" +
		`function Invoke-PackJailNative {
  param([string] $CommandName, [string[]] $CommandArgs)
  $Native = Get-Command $CommandName -CommandType Application -ErrorAction Stop
  & $Native.Source @CommandArgs
}

function Invoke-PackJailWrap {
  param([string] $CommandName, [Parameter(ValueFromRemainingArguments=$true)] [string[]] $CommandArgs)
  $Subcommand = if ($CommandArgs.Length -gt 0) { $CommandArgs[0] } else { "" }
  switch ("${CommandName}:${Subcommand}") {
    { @(
      "npm:install", "npm:i", "npm:ci", "npm:add", "npm:update", "npm:up", "npm:rebuild", "npm:dedupe",
      "pnpm:install", "pnpm:i", "pnpm:add", "pnpm:update", "pnpm:up", "pnpm:ci",
      "yarn:", "yarn:install", "yarn:add", "yarn:upgrade",
      "bun:install", "bun:i", "bun:add", "bun:update", "bun:upgrade"
    ) -contains $_ } {
      & $script:PackJailBin $CommandName @CommandArgs
      return
    }
    default {
      Invoke-PackJailNative $CommandName $CommandArgs
      return
    }
  }
}

function npm { Invoke-PackJailWrap npm @args }
function pnpm { Invoke-PackJailWrap pnpm @args }
function yarn { Invoke-PackJailWrap yarn @args }
function bun { Invoke-PackJailWrap bun @args }
` + endMarker + "\n"
}

func upsertBlock(path, block string) (bool, error) {
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	next := stripBlock(string(old))
	if next != "" {
		if !strings.HasSuffix(next, "\n") {
			next += "\n"
		}
		next += "\n"
	}
	next += block
	if string(old) == next {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(path, []byte(next), 0o644)
}

func removeBlock(path string) (bool, error) {
	old, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	next := stripBlock(string(old))
	if next == string(old) {
		return false, nil
	}
	return true, os.WriteFile(path, []byte(next), 0o644)
}

func stripBlock(s string) string {
	start := strings.Index(s, beginMarker)
	if start < 0 {
		return s
	}
	end := strings.Index(s[start:], endMarker)
	if end < 0 {
		return s
	}
	end += start + len(endMarker)
	if end < len(s) && s[end] == '\n' {
		end++
	}
	return strings.TrimRight(s[:start], "\n") + s[end:]
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func powershellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func FormatResult(action string, files []string) string {
	if len(files) == 0 {
		return fmt.Sprintf("[packjail] shell %s already up to date\n", action)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[packjail] shell %s updated:\n", action)
	for _, f := range files {
		fmt.Fprintf(&b, "  %s\n", f)
	}
	fmt.Fprintln(&b, "[packjail] restart your shell for changes to take effect")
	return b.String()
}
