package browser

import "fmt"

// ProfileInUseError identifies the process holding a persistent Chrome profile.
type ProfileInUseError struct {
	Dir, Command string
	PID          int
}

func (e *ProfileInUseError) Error() string {
	name := e.Command
	if name == "" {
		name = "another process"
	}
	return fmt.Sprintf("the profile %s is in use by %s (pid %d). Close it, or run with -profile \"\" for a temporary profile", e.Dir, name, e.PID)
}
