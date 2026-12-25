package sim

import (
	"os"
	"reflect"
	"testing"
	"time"

	"morneven.com/gemora-world-pulse/internal/worldpack"
)

func gemora(t *testing.T, seed uint64) *Engine {
	t.Helper()
	p, err := worldpack.Load("../../worldpacks/gemora")
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(p, seed)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestCivilTimeAndPrerequisites(t *testing.T) {
	p := gemora(t, 0).Pack()
	date := func(day int64) GemoraDate { return ComputeDate(day, p.World.Calendar, p.LoreCycles) }
	if d := date(0); d.Year != 0 || d.DayOfMonth != 1 || d.Month != 1 || d.Weekday != "Auren" {
		t.Fatal(d)
	}
	if d := date(363); d.MonthName != "Evendel" || d.DayOfMonth != 28 || !d.IsYearEnd || !d.IsWeekEnd || d.Quarter != 4 {
		t.Fatal(d)
	}
	if d := date(364); d.Year != 1 || d.Month != 1 || d.Weekday != "Auren" {
		t.Fatal(d)
	}
	if PresentTick-WarTick != 18200 || date(PresentTick).Formatted != "Silen, 16 Halwen 64 YAR" {
		t.Fatal(date(PresentTick))
	}
	if tick, h, m, s := LocalClock(DayLength-time.Millisecond, 0); tick != PresentTick || h != 25 || m != 59 || s != 59 {
		t.Fatal(tick, h, m, s)
	}
	if tick, h, m, s := LocalClock(18*time.Hour, 8); tick != PresentTick+1 || h+m+s != 0 {
		t.Fatal(tick, h, m, s)
	}
	if tick, h, _, _ := LocalClock(8*time.Hour-time.Millisecond, -8); tick != PresentTick-1 || h != 25 {
		t.Fatal(tick, h)
	}
	var reviews []int
	for year := 0; year <= 66; year++ {
		counts := map[string]int{}
		for _, o := range CalendarForYear(year) {
			counts[o.ID]++
			if o.ID == "review" {
				reviews = append(reviews, year)
			}
			if o.ID == "catalogue" && o.Day > 91 {
				t.Fatal(o)
			}
			d := date(int64(year*364 + o.Day - 1))
			found := false
			for _, a := range d.Observances {
				if a == o {
					found = true
				}
			}
			if !found {
				t.Fatal(d, o)
			}
		}
		for id, first := range map[string]int{"pact": 3, "founding": 6, "light": 15, "charter": 17, "veil": 22, "badge-4": 17} {
			if counts[id] > 1 || (counts[id] == 1) != (year >= first) {
				t.Fatal(id, year, counts[id])
			}
		}
	}
	if !reflect.DeepEqual(reviews, []int{26, 36, 46, 56, 66}) {
		t.Fatal(reviews)
	}
}

func TestBridgeAndRecovery(t *testing.T) {
	e := gemora(t, 0)
	drills := map[int]int{}
	counts := map[string]int{}
	for e.Tick() <= PresentTick {
		day := e.StepDay()
		for _, ev := range day.Events {
			counts[ev.Kind]++
			if day.Date.Year == 63 && ev.Kind == "drill" {
				drills[day.Date.Quarter]++
			}
		}
		if day.Date.IsYearEnd {
			snap := e.Snapshot()
			for _, f := range snap.Factions {
				if f.AtWar {
					t.Fatal("unapproved war", f.ID)
				}
			}
			for _, r := range snap.Regions {
				if r.Population <= 0 || (r.ID == "lira" && r.Population <= 50000) || (r.ID == "iron" && r.Population <= 25000) {
					t.Fatal(r)
				}
			}
			if snap.GlobalCPI < 45 || snap.GlobalCPI > 250 {
				t.Fatal(day.Date, snap.GlobalCPI)
			}
		}
	}
	for q := 1; q <= 4; q++ {
		if drills[q] != 1 {
			t.Fatal(drills)
		}
	}
	for _, key := range []string{"crossing_closed", "crossing_open", "food_watch", "food_recovered", "migration", "planting"} {
		if counts[key] == 0 {
			t.Fatal(counts)
		}
	}
	saved, err := os.ReadFile("../../worldpacks/gemora/present.gz")
	if err != nil {
		t.Fatal(err)
	}
	restored := gemora(t, 99)
	if err := restored.LoadCheckpoint(saved); err != nil {
		t.Fatal(err)
	}
	if e.StateHash() != restored.StateHash() {
		t.Fatal("rebuild chronicle and present.gz")
	}
	for i := 0; i < 112; i++ {
		if !reflect.DeepEqual(e.StepDay(), restored.StepDay()) {
			t.Fatal("diverged on day", i)
		}
	}
	if e.StateHash() != restored.StateHash() {
		t.Fatal("checkpoint replay mismatch")
	}
	p := e.Pack()
	p.Regions[0].Name += " (amended)"
	changed, err := NewEngine(p, 0)
	if err != nil {
		t.Fatal(err)
	}
	if changed.LoadCheckpoint(saved) == nil {
		t.Fatal("accepted incompatible pack")
	}
}

func TestEscalationRequiresAuthor(t *testing.T) {
	e := gemora(t, 0)
	e.StepDay()
	if err := e.SetDiplomacy(e.pack.Factions[0].ID, e.pack.Factions[1].ID, "embargo", ""); err != nil {
		t.Fatal(err)
	}
	e.proposeWar(1, 0)
	first := e.Proposals()[0]
	if _, err := e.Decide(first.ID, first.Tick-1, true); err == nil {
		t.Fatal("stale approval")
	}
	if _, err := e.Decide(first.ID, first.Tick, false); err != nil || len(e.Proposals()) != 0 || e.getDiplomacy(0, 1) != "embargo" {
		t.Fatal(err)
	}
	e.StepDay()
	e.proposeWar(0, 1)
	p := e.Proposals()[0]
	result, err := e.Decide(p.ID, p.Tick, true)
	if err != nil || e.getDiplomacy(0, 1) != "war" || len(result.Events) != 1 || result.Events[0].Tick != e.Tick()-1 {
		t.Fatal(err, result)
	}
	if _, err := e.Decide(p.ID, p.Tick, true); err == nil {
		t.Fatal("duplicate approval")
	}
}

func TestStormAndShipment(t *testing.T) {
	e := gemora(t, 0)
	d := ComputeDate(e.Tick(), e.pack.World.Calendar, e.pack.LoreCycles)
	change := func(weather WeatherState) {
		e.tickEvents = nil
		e.weather[e.regionMap["lira"]] = weather
		e.stepTradeRoutes(d, .1)
		e.reportChanges(d)
	}
	change(WeatherStorm)
	cause := e.life.Closures["lira-meratus"]
	if cause == "" || len(e.pendingNews) == 0 {
		t.Fatal("no crossing warning")
	}
	change(WeatherStorm)
	if len(e.tickEvents) > 0 {
		t.Fatal("repeated alert", e.tickEvents)
	}
	change(WeatherClear)
	reopened := false
	for _, ev := range e.tickEvents {
		if ev.Kind == "crossing_open" && ev.CauseEventID == cause {
			reopened = true
		}
	}
	if !reopened {
		t.Fatal(e.tickEvents)
	}
	base := e.stock[0]
	e.life.Cargo = []Shipment{{Due: e.tick + 1, Slot: 0, Qty: 30}}
	e.receiveCargo()
	if e.stock[0] != base {
		t.Fatal("early shipment")
	}
	e.tick++
	e.receiveCargo()
	e.receiveCargo()
	if e.stock[0] != base+30 {
		t.Fatal("cargo lost or duplicated")
	}
}
