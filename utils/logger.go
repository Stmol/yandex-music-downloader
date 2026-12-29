package utils

import (
	"fmt"
	"os"
)

const DefaultDebugLogPath = "debug.log"

// Debug appends a message to the debug log when the DEBUG environment
// variable is set; without DEBUG it does nothing.
func Debug(message string) error {
	if os.Getenv("DEBUG") == "" {
		return nil
	}

	f, err := os.OpenFile(DefaultDebugLogPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("failed to open log file: %w", err)
	}
	defer f.Close()

	if _, err := f.WriteString(message + "\n"); err != nil {
		return fmt.Errorf("failed to write to log: %w", err)
	}

	return nil
}

// CleanDebugLog truncates the debug log when it exists.
func CleanDebugLog() error {
	if _, err := os.Stat(DefaultDebugLogPath); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("failed to stat log file: %w", err)
	}

	if err := os.Truncate(DefaultDebugLogPath, 0); err != nil {
		return fmt.Errorf("failed to truncate log file: %w", err)
	}
	return nil
}
