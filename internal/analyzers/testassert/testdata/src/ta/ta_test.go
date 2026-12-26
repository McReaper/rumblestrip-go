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

func equal(tb testing.TB, got, want int) {
	tb.Helper()
	if got != want {
		tb.Errorf("got %d, want %d", got, want)
	}
}

func TestDelegatesToATBHelper(t *testing.T) {
	n, _ := Do()
	equal(t, n, 1)
}

func TestDelegatesToATBHelperInASubtest(t *testing.T) {
	t.Run("one", func(t *testing.T) {
		n, _ := Do()
		equal(t, n, 1)
	})
}

type tfixture struct {
	t *testing.T
}

func newFixture(t *testing.T) *tfixture {
	return &tfixture{t: t}
}

func (f *tfixture) one() {
	f.t.Helper()
	if n, _ := Do(); n != 1 {
		f.t.Errorf("n = %d", n)
	}
}

func (f *tfixture) nothing() {}

func TestUsesAFixtureThatHoldsTheT(t *testing.T) {
	newFixture(t).one()
}

func TestUsesAFixtureThatChecksNothing(t *testing.T) { // want `M6: TestUsesAFixtureThatChecksNothing only fails`
	newFixture(t).nothing()
}

func TestOnlyLogs(t *testing.T) { // want `M6: TestOnlyLogs only fails`
	n, _ := Do()
	t.Log(n)
}

type emb struct {
	*testing.T
}

func newEmb(t *testing.T) emb {
	return emb{t}
}

func (e emb) one() {
	if n, _ := Do(); n != 1 {
		e.Errorf("n = %d", n)
	}
}

func TestUsesAFixtureThatEmbedsTheT(t *testing.T) {
	newEmb(t).one()
}

type embTB struct {
	testing.TB
}

func (e embTB) one() {
	if n, _ := Do(); n != 1 {
		e.Fatalf("n = %d", n)
	}
}

func TestUsesAFixtureThatEmbedsATB(t *testing.T) {
	embTB{t}.one()
}

func testValue(t *testing.T) {
	if n, _ := Do(); n != 1 {
		t.Error(n)
	}
}

func TestRunsANamedSubtest(t *testing.T) {
	t.Run("value", testValue)
}

func testNothing(t *testing.T) {}

func TestRunsANamedSubtestThatChecksNothing(t *testing.T) { // want `M6: TestRunsANamedSubtestThatChecksNothing only fails`
	t.Run("nothing", testNothing)
}

func equalOf[V comparable](t *testing.T, got, want V) {
	if got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestDelegatesToAGenericHelper(t *testing.T) {
	n, _ := Do()
	equalOf[int](t, n, 1)
	equalOf(t, n, 1)
}

func noop[V any](t *testing.T, v V) {}

func TestDelegatesToAnEmptyGenericHelper(t *testing.T) { // want `M6: TestDelegatesToAnEmptyGenericHelper only fails`
	noop(t, 1)
	noop[int](t, 1)
}
