package features_test

import "github.com/cucumber/godog"

/*
++ notes.feature
*/

// WHY: archiving a note is a step of its own.
func archiveSteps(sc *godog.ScenarioContext) {
	sc.Step(`^the note "([^"]*)" is archived$`, archived)
}

func archived(string) error {
	return nil
}
