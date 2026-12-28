package updater

// applyOptions carries the runtime facts a platform installer needs.
type applyOptions struct {
	StableDir    string
	RelaunchPath string
	PID          int
}

// shellQuote quotes a value for safe use inside a single quoted shell word.
func shellQuote(value string) string {
	quoted := "'"
	for _, character := range value {
		if character == '\'' {
			quoted += "'\\''"
			continue
		}
		quoted += string(character)
	}
	return quoted + "'"
}
