package paths

func userDataDir() (string, error) {
	return fromEnv("LOCALAPPDATA")
}
