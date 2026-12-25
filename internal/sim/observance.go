package sim

import (
	"fmt"
	"time"
)

const (
	DaysPerYear            = 364
	DayLength              = 26 * time.Hour
	IntervalsPerDay        = 52
	SlotLength             = 30 * time.Minute
	CoverDay               = 3*28 + 22 // zero-based
	OarsDay                = 5*28 + 18
	VictoryDay             = 10*28 + 15 // zero-based, 16th of month eleven (Halwen)
	WarTick          int64 = 14*DaysPerYear + VictoryDay
	PresentTick      int64 = WarTick + 50*DaysPerYear
)

// Coordinates are east-positive. Offset is in Gemora hours, not terrestrial time zones.
func LocalClock(elapsed time.Duration, offset int) (int64, int, int, int) {
	local := elapsed + time.Duration(offset)*time.Hour
	seconds := int64(local / time.Second)
	if local < 0 && local%time.Second != 0 {
		seconds--
	}
	const day = 26 * 3600
	within := (seconds%day + day) % day
	return PresentTick + (seconds-within)/day, int(within / 3600), int(within / 60 % 60), int(within % 60)
}

// LocalClockSlot maps elapsed UTC duration to a Gemora day tick, 30-minute slot (0..51), and civil time.
func LocalClockSlot(elapsed time.Duration, offset int) (day int64, slot, hour, minute, second int) {
	day, hour, minute, second = LocalClock(elapsed, offset)
	slot = (hour*60 + minute) / 30
	if slot >= IntervalsPerDay {
		slot = IntervalsPerDay - 1
	}
	return day, slot, hour, minute, second
}

type Observance struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Day      int    `json:"day"` // 1..364
	Since    int    `json:"since"`
	Interval int    `json:"interval"`
	Hour     int    `json:"hour"`
	Rite     string `json:"rite"`
}

// Dates within the year and the start of new traditions are editorial additions.
// Institute-wide observances are scheduled locally, never extra calendar days.
var Celebrations = []Observance{
	{"dawn", "First Violet Dawn", 1, 1, 1, 6, "Families hang a shard of violet glass at the threshold and read the names of those lost."},
	{"pact", "Sharing Day", 39, 3, 1, 12, "Two households exchange a meal and a seed. Neither gift may be sold."},
	{"founding", "Institute Day", 53, 6, 1, 9, "The oldest watch hands its lantern to the newest recruit."},
	{"charter", "Charter Reading", 68, 17, 1, 10, "The four divisions read their mandates in the order in which they signed."},
	{"review", "Decennial Charter Review", 68, 26, 10, 11, "The Board reviews the Charter. The Pact of Sharing is outside its mandate."},
	{"catalogue", "Cataloguing Day", 84, 17, 1, 19, "Archive Corps receives the field journals. The Founding History is recited at violet dusk."},
	{"drifters", "Mossback Crossing", 122, 18, 1, 7, "Handlers open a shaded migration lane and leave the forest paths quiet."},
	{"light", "Day of Light", VictoryDay + 1, 15, 1, 14, "One minute of silence at 14:00 local time. A procession follows at violet dusk."},
	{"veil", "Day of First Cover", CoverDay + 1, 22, 1, 8, "Mechanics test the Violet Veil while field teams maintain the cordon."},
	{"tide", "Returning Oars", OarsDay + 1, 24, 1, 19, "At Morneven headquarters on Lirang Isle, boat crews light the inlet for the last returning ferry."},
	{"winter", "Night of Embers", 358, 16, 1, 20, "Relay keepers open communal kitchens and replenish the winter reserves."},
}

func (d GemoraDate) CelebratedAt(site string) bool {
	for _, o := range d.Observances {
		if (o.ID != "tide" || site == "lira") && (o.ID != "drifters" || site == "hollows") {
			return true
		}
	}
	return false
}

// CalendarRules includes future recurrences for clients viewing another local year.
func CalendarRules() []Observance {
	rules := append([]Observance(nil), Celebrations...)
	for q := 1; q <= 4; q++ {
		rules = append(rules, badge(q))
	}
	return rules
}
func badge(q int) Observance {
	return Observance{fmt.Sprintf("badge-%d", q), "First Badge", 91 * q, 17, 1, 16, "New personnel receive their first clearance badge."}
}
func CalendarForYear(year int) []Observance {
	var events []Observance
	for _, o := range CalendarRules() {
		if year >= o.Since && (year-o.Since)%o.Interval == 0 {
			events = append(events, o)
		}
	}
	return events
}

// A drill is only disclosed on the day. No future drill times in calendar feeds.
func observances(d GemoraDate) []Observance {
	var list []Observance
	for _, o := range Celebrations {
		if d.DayOfYear == o.Day && d.Year >= o.Since && (d.Year-o.Since)%o.Interval == 0 {
			list = append(list, o)
		}
	}
	if d.Year >= 17 && d.DayOfYear%91 == 0 {
		q := d.DayOfYear / 91
		list = append(list, badge(q))
	}
	return list
}
