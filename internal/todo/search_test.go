package todo

import (
	"fmt"
	"testing"
)

func TestFilteredListFindsGrandchildBeforeLimit(t *testing.T) {
	e := periodEngine(t)
	tx, err := e.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	day := today(e.localNow())
	for i := 0; i < 502; i++ {
		id := fmt.Sprintf("root-%03d", i)
		r := Task{ID: id, LogicalID: id, RootID: id, Title: "其他任务", Status: "pending", Date: &day, Order: i, Version: 1, CreatedAt: e.now().UnixMilli()}
		if i < 2 {
			r = setState(r, true, e.now().UnixMilli())
		}
		if err = putTask(tx, r); err != nil {
			t.Fatal(err)
		}
		if i == 501 {
			for j, title := range []string{"中间层", "季度 报销Ａ"} {
				parent := r.ID
				r.ID = ID()
				r.ParentID = &parent
				r.LogicalID = r.ID
				r.Title = title
				r.Date = nil
				if j == 1 {
					r.TagIDs = []string{"important", "urgent"}
				}
				if err = putTask(tx, r); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	f := &TaskFilter{HideCompleted: true, Mode: "all", Tags: []string{"important", "urgent"}}
	for _, term := range []string{"季度报销a", "jdbxa", "紧急"} {
		f.Text = term
		q, er := e.Query(Query{View: "day", Date: day, Limit: 2, Filter: f})
		if er != nil || len(q.Tasks) != 3 || len(q.Matches) != 3 || q.Counts["matched"] != 1 || q.Counts["total"] != 502 || q.Counts["done"] != 2 || q.Truncated {
			t.Fatal(term, q.Counts, len(q.Tasks), q.Matches, er)
		}
	}
	f.Exclude = []string{"urgent"}
	if q, er := e.Query(Query{View: "all", Filter: f}); er != nil || len(q.Tasks) != 0 {
		t.Fatal(q.Counts, er)
	}
	hits, er := e.GlobalSearch("jdbxa", 0)
	if er != nil || len(hits) != 1 || hits[0].Context != "中间层" {
		t.Fatal(hits, er)
	}
}

func TestFollowUpReturnsWaitingTaskOnceWhenDue(t *testing.T) {
	e := periodEngine(t)
	r := mustRoot(t, e, "等待反馈", nil)
	c := cmd(t, e, r)
	c.Title, c.Color, c.Postpone = r.Title, "none", "inherit"
	c.Details = &DetailEdit{TaskDetails: TaskDetails{WaitingFor: "法务", FollowUp: today(e.localNow().AddDate(0, 0, 1))}}
	if _, err := e.Update(c); err != nil {
		t.Fatal(err)
	}
	check := func(n int) {
		t.Helper()
		q, err := e.Query(Query{View: "day", Date: today(e.localNow()), Filter: &TaskFilter{Waiting: "active"}})
		if err != nil || len(q.FollowUps) != n || n > 0 && (q.FollowUps[0].ID != r.ID || q.FollowUps[0].Snippet != "法务") {
			t.Fatal(q.FollowUps, err)
		}
	}
	check(0)
	advance(t, e, 1)
	check(1)
	c = cmd(t, e, r)
	c.Completed = true
	if _, err := e.Complete(c); err != nil {
		t.Fatal(err)
	}
	check(0)
}
