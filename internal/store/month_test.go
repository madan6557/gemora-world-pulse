package store

import (
	"path/filepath"
	"reflect"
	"testing"

	"morneven.com/gemora-world-pulse/internal/sim"
	"morneven.com/gemora-world-pulse/internal/worldpack"
)

func TestDirectMonthlyRollup(t *testing.T) {
	p, err := worldpack.GenerateDraftPack("starter-mvp")
	if err != nil {
		t.Fatal(err)
	}
	e, err := sim.NewEngine(p, 2813)
	if err != nil {
		t.Fatal(err)
	}
	path := t.TempDir()
	db := func(name string) *SQLiteStore {
		s, err := OpenSQLite(filepath.Join(path, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	one, two := db("direct.db"), db("daily.db")
	rows := e.StepDays(56)
	id := p.World.ID
	if _, err := one.SaveColdMonth(id, rows[:27]); err == nil {
		t.Fatal("incomplete")
	}
	if _, err := one.SaveColdMonth(id, rows[1:29]); err == nil {
		t.Fatal("misaligned")
	}
	if _, err := one.SaveColdMonth(id, rows[:28]); err != nil {
		t.Fatal(err)
	}
	if err := two.SaveTickBatch(id, rows); err != nil {
		t.Fatal(err)
	}
	if _, err := two.CompactHistory(id, 56, 28, ""); err != nil {
		t.Fatal(err)
	}
	for _, r := range p.Regions {
		for _, c := range p.Commodities {
			a, err := one.GetMarketOHLC(id, r.ID, c.ID, 10)
			if err != nil {
				t.Fatal(err)
			}
			b, err := two.GetMarketOHLC(id, r.ID, c.ID, 10)
			if err != nil || len(a) != 1 || !reflect.DeepEqual(a, b) {
				t.Fatal(err, a, b)
			}
		}
	}
}
