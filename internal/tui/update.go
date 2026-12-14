package tui

// UpdateHandler is installed by the harness: it checks for and installs a
// newer gif release and returns a human-readable summary. Nil means the
// /update command is unavailable in this build.
var UpdateHandler func() (string, error)
