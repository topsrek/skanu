package audit

import (
	"context"
	"database/sql"
	"testing"

	"skanu/app/internal/core"
	"skanu/app/internal/events"

	_ "modernc.org/sqlite"
)

func open(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestChainAndTamper(t *testing.T) {
	db := open(t)
	bus := events.New()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub := bus.Subscribe(ctx)
	l, err := New(db, bus)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		id, err := l.Log(core.WithActor(ctx, "agent:workflow-analyst"), core.LogEntry{Action: "agent.tool_call", EntityType: "agent_run", EntityID: "ar_1", Data: []byte(`{"step":1}`)})
		if err != nil || id == "" {
			t.Fatalf("Log: %v %q", err, id)
		}
	}
	if e := <-sub; e.Type != "log.appended" || e.Seq != 1 {
		t.Fatalf("Ereignis fehlt: %+v", e)
	}
	res, err := l.Verify(ctx)
	if err != nil || !res.OK || res.Entries != 5 {
		t.Fatalf("Kette sollte stimmen: %+v %v", res, err)
	}
	es, err := l.List(ctx, Filter{Actor: "agent:workflow-analyst", Action: "agent."})
	if err != nil || len(es) != 5 || es[0].ID != "a_5" {
		t.Fatalf("List: %v %+v", err, es)
	}

	// Changing or deleting a line is refused by the triggers.
	if _, err := db.Exec(`UPDATE app_log SET actor = 'x' WHERE seq = 3`); err == nil {
		t.Fatal("UPDATE hätte scheitern müssen")
	}
	if _, err := db.Exec(`DELETE FROM app_log WHERE seq = 3`); err == nil {
		t.Fatal("DELETE hätte scheitern müssen")
	}
	// Someone with access to the file drops the trigger and edits a line: Verify notices.
	if _, err := db.Exec(`DROP TRIGGER app_log_no_update`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE app_log SET reason = 'gefälscht' WHERE seq = 3`); err != nil {
		t.Fatal(err)
	}
	res, _ = l.Verify(ctx)
	if res.OK || res.FirstBadSeq != 3 {
		t.Fatalf("Manipulation nicht erkannt: %+v", res)
	}
}

func TestVerifyGapReportsMissingSeq(t *testing.T) {
	db := open(t)
	ctx := context.Background()
	l, err := New(db, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if _, err := l.Log(core.WithActor(ctx, "user:peter"), core.LogEntry{Action: "test", EntityType: "x", EntityID: "1"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`DROP TRIGGER app_log_no_delete`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM app_log WHERE seq = 2`); err != nil {
		t.Fatal(err)
	}
	res, err := l.Verify(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || res.FirstBadSeq != 2 {
		t.Fatalf("Lücke sollte FirstBadSeq=2 melden, bekam %+v", res)
	}
}
