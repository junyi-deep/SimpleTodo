package todo

import "testing"

func TestMoveSiblingsRespectsOrderAndBranch(t *testing.T) {
	e := calendarEngine(t)
	start := mustRoot(t, e, "root", ptr("2026-10-20"))
	a := child(t, e, start, "a")
	b := child(t, e, start, "b")
	c := child(t, e, a, "c")
	dest := mustRoot(t, e, "new", ptr("2026-10-20"))
	tail := child(t, e, dest, "tail")
	ids := []string{b.ID, a.ID}
	rev := e.Revision()
	if err := e.MoveSiblings(ids, dest.ID, tail.ID, rev); err != nil {
		t.Fatal(err)
	}
	m := getTree(t, e, dest.ID)
	if len(m) != 5 || val(m[b.ID].ParentID) != dest.ID || m[c.ID].RootID != dest.ID || m[a.ID].Order >= m[b.ID].Order || m[b.ID].Order >= m[tail.ID].Order {
		t.Fatal("subtree or order changed", m)
	}
	if err := e.MoveSiblings(ids, start.ID, "", rev); err == nil {
		t.Fatal("stale move accepted")
	}
}
func TestMoveSiblingsPreventsBadMoves(t *testing.T) {
	e := calendarEngine(t)
	start := mustRoot(t, e, "root", ptr("2026-10-20"))
	a := child(t, e, start, "a")
	b := child(t, e, start, "b")
	c := child(t, e, a, "c")
	dest := mustRoot(t, e, "new", ptr("2026-10-20"))
	deep := child(t, e, child(t, e, child(t, e, dest, "2"), "3"), "4")
	rev := e.Revision()
	for _, v := range []struct{ a, b, into string }{{a.ID, b.ID, c.ID}, {a.ID, c.ID, dest.ID}, {a.ID, b.ID, deep.ID}} {
		if err := e.MoveSiblings([]string{v.a, v.b}, v.into, "", rev); err == nil || e.Revision() != rev {
			t.Fatal("invalid move accepted", v)
		}
	}
}
func TestMoveSiblingsRoots(t *testing.T) {
	e := calendarEngine(t)
	first := mustRoot(t, e, "a", ptr("2026-10-20"))
	second := mustRoot(t, e, "b", ptr("2026-10-20"))
	dest := mustRoot(t, e, "new", ptr("2026-10-20"))
	if err := e.MoveSiblings([]string{second.ID, first.ID}, dest.ID, "", e.Revision()); err != nil {
		t.Fatal(err)
	}
	m := getTree(t, e, dest.ID)
	if len(m) != 3 || m[first.ID].SeriesID != nil || m[second.ID].RootID != dest.ID {
		t.Fatal(m)
	}
}
