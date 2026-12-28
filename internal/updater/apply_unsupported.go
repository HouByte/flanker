//go:build !darwin && !windows

package updater

// applyPrepared reports that built-in updates are unavailable on this platform.
func applyPrepared(_ preparedRelease, _ applyOptions) error {
	return ErrUnavailable
}
