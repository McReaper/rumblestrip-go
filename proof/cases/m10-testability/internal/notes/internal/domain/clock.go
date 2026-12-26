package domain

import (
	"os"
	"time"
)

func Stamp() string {
	return os.Getenv("NOTES_PREFIX") + time.Now().Format(time.RFC3339)
}

func Configured() bool {
	_, set := os.LookupEnv("NOTES_PREFIX")
	return set || len(os.Environ()) == 0
}

func Age(born time.Time) time.Duration {
	return time.Since(born) - time.Until(born)
}
