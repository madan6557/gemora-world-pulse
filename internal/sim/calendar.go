package sim

import (
	"fmt"
	"math"

	"morneven.com/gemora-world-pulse/internal/worldpack"
)

// GemoraDate represents a point in Gemora's canonical 28/13 astronomical calendar.
type GemoraDate struct {
	Weekday         string       `json:"weekday,omitempty"`
	Quarter         int          `json:"quarter"`
	Observances     []Observance `json:"observances,omitempty"`
	Tick            int64        `json:"tick"`
	Year            int          `json:"year"`
	Month           int          `json:"month"`        // 1..13 (0 on festival/leap days)
	MonthName       string       `json:"month_name"`   // e.g. "Aurelia" or festival name
	DayOfMonth      int          `json:"day_of_month"` // 1..28 (0 on festival/leap days)
	DayOfYear       int          `json:"day_of_year"`  // 1..365 (366 on leap year)
	Season          string       `json:"season"`
	IsFestivalDay   bool         `json:"is_festival_day"`
	IsLeapDay       bool         `json:"is_leap_day"`
	MoonPhase       float64      `json:"moon_phase"`       // 0.0 new moon .. 0.5 full moon .. 1.0 new
	TideFactor      float64      `json:"tide_factor"`      // 1.0 baseline, spikes at full/new moon
	VioletDawnIndex float64      `json:"violet_dawn_idx"`  // 0..1 refraction intensity
	GemosphereLevel float64      `json:"gemosphere_level"` // active layer resonance
	IsWeekEnd       bool         `json:"is_week_end"`
	IsMonthEnd      bool         `json:"is_month_end"`
	IsSeasonStart   bool         `json:"is_season_start"`
	IsYearEnd       bool         `json:"is_year_end"`
	Formatted       string       `json:"formatted"`
}

func daysInYear(cal worldpack.CalendarConfig, year int) (total int, leap bool) {
	total = cal.MonthsPerYear*cal.DaysPerMonth + cal.FestivalDays
	if cal.LeapEveryYears > 0 && year%cal.LeapEveryYears == 0 {
		total++
		leap = true
	}
	return total, leap
}

// ComputeDate converts a monotonically increasing tick (0-indexed days) to a GemoraDate.
func ComputeDate(tick int64, cal worldpack.CalendarConfig, lore worldpack.LoreConfig) GemoraDate {
	if tick < 0 {
		tick = 0
	}
	rem := tick
	year := cal.StartYear
	var yDays int
	var isLeapYear bool
	if cal.FestivalDays == 0 && cal.LeapEveryYears == 0 {
		year += int(rem / DaysPerYear)
		rem %= DaysPerYear
	}
	for {
		yDays, isLeapYear = daysInYear(cal, year)
		if rem < int64(yDays) {
			break
		}
		rem -= int64(yDays)
		year++
	}
	doy := int(rem) + 1
	regularDays := cal.MonthsPerYear * cal.DaysPerMonth

	d := GemoraDate{
		Tick:      tick,
		Year:      year,
		DayOfYear: doy, Quarter: min(4, (doy-1)/91+1),
		IsYearEnd: doy == yDays,
	}

	if doy <= regularDays {
		mIdx := (doy - 1) / cal.DaysPerMonth
		dom := ((doy - 1) % cal.DaysPerMonth) + 1
		d.Month = mIdx + 1
		d.DayOfMonth = dom
		d.MonthName = cal.MonthNames[mIdx]
		d.Season = cal.SeasonByMonth[mIdx]
		d.IsWeekEnd = dom%7 == 0
		d.IsMonthEnd = dom == cal.DaysPerMonth
		if dom == 1 && (mIdx == 0 || cal.SeasonByMonth[mIdx] != cal.SeasonByMonth[mIdx-1]) {
			d.IsSeasonStart = true
		}
		d.MoonPhase = float64(dom-1) / float64(cal.DaysPerMonth)
		d.Formatted = fmt.Sprintf("Y%03d-%02d-%02d (%s)", d.Year, d.Month, d.DayOfMonth, d.MonthName)
	} else {
		extra := doy - regularDays
		if extra <= cal.FestivalDays {
			d.IsFestivalDay = true
			d.MonthName = cal.FestivalDayName
			d.Season = "Festival"
			d.Formatted = fmt.Sprintf("Y%03d-FEST-%d (%s)", d.Year, extra, cal.FestivalDayName)
		} else {
			d.IsLeapDay = true
			d.MonthName = "Resonance Leap"
			d.Season = "Intercalary"
			d.Formatted = fmt.Sprintf("Y%03d-LEAP", d.Year)
		}
		d.MoonPhase = 0.5
		if !isLeapYear {
			d.IsLeapDay = false
		}
	}

	if len(cal.Days) == 7 {
		d.Weekday = cal.Days[tick%7]
		d.Observances = observances(d)
		d.IsFestivalDay = len(d.Observances) > 0
		d.Formatted = fmt.Sprintf("%s, %d %s %d YAR", d.Weekday, d.DayOfMonth, d.MonthName, d.Year)
	}
	// Spring tides peak at new moon (0.0/1.0) and full moon (0.5).
	d.TideFactor = 1.0 + lore.FullMoonTideAmp*math.Abs(math.Cos(2*math.Pi*d.MoonPhase))

	cycle := lore.VioletDawnCycleDays
	if cycle <= 0 {
		cycle = 28
	}
	vdPhase := float64(tick%int64(cycle)) / float64(cycle)
	d.VioletDawnIndex = round4(0.5 + 0.5*math.Sin(2*math.Pi*vdPhase))

	monthMod := 1.0
	if d.Month >= 1 && d.Month <= len(lore.MonthlyResonanceMod) {
		monthMod = lore.MonthlyResonanceMod[d.Month-1]
	}
	annualWave := math.Sin(2 * math.Pi * float64(doy) / float64(yDays))
	d.GemosphereLevel = round4(clamp(lore.GemosphereBaseLevel*monthMod+lore.GemosphereAmplitude*annualWave, 0.1, 2.0))
	return d
}
