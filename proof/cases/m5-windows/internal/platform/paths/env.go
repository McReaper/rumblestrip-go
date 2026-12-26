package paths

import "os"

func fromEnv(name string) (string, error) {
	if dir := os.Getenv(name); dir != "" {
		return dir, nil
	}
	return "", ErrNoDataDir
}
