package project

// Manager is one of the supported JS package managers. Anything else
// is "Unknown" — packjail still wraps it but warns the user.
type Manager string

const (
	NPM     Manager = "npm"
	PNPM    Manager = "pnpm"
	Yarn    Manager = "yarn"
	Bun     Manager = "bun"
	Unknown Manager = ""
)

// IsKnown reports whether m is one of the package managers we ship
// first-class support for.
func (m Manager) IsKnown() bool {
	switch m {
	case NPM, PNPM, Yarn, Bun:
		return true
	}
	return false
}

// FromCommand maps the user-supplied command name to a Manager.
func FromCommand(cmd string) Manager {
	switch cmd {
	case "npm":
		return NPM
	case "pnpm":
		return PNPM
	case "yarn":
		return Yarn
	case "bun":
		return Bun
	}
	return Unknown
}
