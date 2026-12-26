package ta

import (
	"errors"
	"tahelp"
	"testing"
)

func TestOnlyChecksTheError(t *testing.T) { // want `M6: TestOnlyChecksTheError only fails on an error or a nil`
	_, err := Do()
	if err != nil {
		t.Fatal(err)
	}
}

func TestOnlyChecksNil(t *testing.T) { // want `M6: TestOnlyChecksNil only fails`
	p := new(int)
	if p == nil {
		t.Error("nil")
	}
}

func TestNeverFails(t *testing.T) { // want `M6: TestNeverFails only fails`
	_, _ = Do()
}

func TestChecksTheValue(t *testing.T) {
	n, err := Do()
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("n = %d", n)
	}
}

func TestExpectsARefusal(t *testing.T) {
	if _, err := Do(); err == nil {
		t.Fatal("accepted")
	}
}

func TestChecksTheKindOfError(t *testing.T) {
	if _, err := Do(); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestInASubtest(t *testing.T) {
	t.Run("value", func(t *testing.T) {
		if n, _ := Do(); n != 1 {
			t.Error(n)
		}
	})
}

func helper(t *testing.T) {}

func TestDelegatesToAnEmptyHelper(t *testing.T) { // want `M6: TestDelegatesToAnEmptyHelper only fails`
	helper(t)
}

func mustDo(t *testing.T) int {
	t.Helper()
	n, err := Do()
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDelegatesToAHelperThatChecksTheError(t *testing.T) { // want `M6: TestDelegatesToAHelperThatChecksTheError only fails`
	_ = mustDo(t)
}

func assertOne(t *testing.T, n int) {
	t.Helper()
	if n != 1 {
		t.Errorf("n = %d", n)
	}
}

func checkDo(t *testing.T) {
	t.Helper()
	assertOne(t, mustDo(t))
}

func TestDelegatesToAHelperThatAsserts(t *testing.T) {
	checkDo(t)
}

func loop(t *testing.T, n int) {
	if n > 0 {
		loop(t, n-1)
	}
}

func TestDelegatesToARecursiveHelper(t *testing.T) { // want `M6: TestDelegatesToARecursiveHelper only fails`
	loop(t, 3)
}

type fixture struct{}

func (fixture) check(t *testing.T) {
	if n, _ := Do(); n != 1 {
		t.Error(n)
	}
}

func TestDelegatesToAMethod(t *testing.T) {
	fixture{}.check(t)
}

func TestDelegatesToAnotherPackage(t *testing.T) {
	n, _ := Do()
	tahelp.Equal(t, n, 1)
}

func TestMain(m *testing.M) {
	m.Run()
}
