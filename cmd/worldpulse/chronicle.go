package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"morneven.com/gemora-world-pulse/internal/sim"
	"morneven.com/gemora-world-pulse/internal/worldpack"
)

type annual struct {
	Year       int                  `json:"year"`
	Place      string               `json:"place"`
	Title      string               `json:"title"`
	Story      string               `json:"story"`
	Population float64              `json:"population"`
	CPI        float64              `json:"cpi"`
	IDRPerKRM  float64              `json:"idr_per_krm"`
	Regions    map[string]*regional `json:"regions"`
	Down       []string             `json:"closed"`
	Events     int                  `json:"events"`
}
type regional struct {
	Population float64 `json:"population"`
	Food       float64 `json:"food"`
	Mood       float64 `json:"mood"`
	Weather    string  `json:"weather"`
	Temp       float64 `json:"temp"`
	Storms     int     `json:"storms"`
	Shortfalls int     `json:"shortfalls"`
	Dispatch   string  `json:"dispatch,omitempty"`
}

func cmdChronicle(args []string) error {
	fs := flag.NewFlagSet("chronicle", flag.ContinueOnError)
	dir := fs.String("world", "worldpacks/gemora", "Gemora pack directory")
	web := fs.String("out", "../morneven-website/public/gemora", "atlas directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, err := worldpack.Load(*dir)
	if err != nil {
		return err
	}
	if p.World.ID != worldpack.CanonID {
		return fmt.Errorf("chronicle requires the Gemora pack")
	}
	e, err := sim.NewEngine(p, 0)
	if err != nil {
		return err
	}
	f, err := os.Open(filepath.Join(*dir, "years.tsv"))
	if err != nil {
		return err
	}
	defer f.Close()
	csvIn := csv.NewReader(f)
	csvIn.Comma = '\t'
	csvIn.FieldsPerRecord = 4
	rows, err := csvIn.ReadAll()
	if err != nil || len(rows) != 51 {
		return fmt.Errorf("expected 51 anniversary entries, got %d: %v", len(rows), err)
	}
	start := time.Now()
	var history []annual
	var brief strings.Builder
	brief.WriteString("# Kronik Gemora · 14–64 YAR\n\nSetiap entri adalah potret pada 16 Halwen. Catatan tahunan meliputi masa sejak potret sebelumnya. Teks penghubung dan tanggal selain patokan pencipta merupakan rekonstruksi kreatif. Angka berasal dari simulasi dengan seed 6557.\n\n")
	for i, rec := range rows {
		year := 14 + i
		a := annual{Year: year, Place: rec[1], Title: rec[2], Story: rec[3], Regions: map[string]*regional{}, Down: []string{}}
		for _, r := range p.Regions {
			a.Regions[r.ID] = &regional{}
		}
		if rec[0] != strconv.Itoa(year) || a.Regions[a.Place] == nil {
			return fmt.Errorf("check year %d", year)
		}
		target := sim.WarTick + int64(i)*sim.DaysPerYear
		for e.Tick() <= target {
			res := e.StepDay()
			for _, w := range res.WeatherRows {
				if w.Weather == "Storm" {
					a.Regions[w.RegionID].Storms++
				}
			}
			for _, ev := range res.Events {
				a.Events++
				if ev.Kind == "diplomacy_change" && strings.HasSuffix(ev.Message, "→ war") {
					return fmt.Errorf("unapproved war in %d", year)
				}
				if r := a.Regions[ev.Target]; r != nil && ev.Kind != "observance" {
					r.Dispatch = ev.Date + " · " + ev.Message
					if ev.Kind == "food_watch" {
						r.Shortfalls++
					}
				}
			}
		}
		s := e.Snapshot()
		if s.Date.Year != year || s.Date.Tick != target {
			return fmt.Errorf("calendar drift at %d", year)
		}
		a.Population = s.TotalPopulation
		a.CPI = s.GlobalCPI
		a.IDRPerKRM = s.IDRPerKRM
		for _, rt := range s.Routes {
			if !rt.Active {
				a.Down = append(a.Down, rt.ID)
			}
		}
		for _, r := range s.Regions {
			z := a.Regions[r.ID]
			z.Population = r.Population
			z.Food = r.FoodSecurity
			z.Mood = r.Sentiment
			z.Weather = r.Weather
			z.Temp = r.TempC
			if r.ID == "lira" && r.Population < 50000 {
				return fmt.Errorf("Lirang core population contradicts the archive at %d", year)
			}
			if r.ID == "iron" && r.Population < 25000 {
				return fmt.Errorf("Iron Citadel frontline population contradicts the archive at %d", year)
			}
		}
		history = append(history, a)
		fmt.Fprintf(&brief, "## %d YAR · %s\n\n%s\n\nPenduduk tercatat %.0f · Indeks harga %.2f · Kurs referensi 1 KRM = Rp %.2f · %d kejadian · %d rute tertutup saat pendataan.\n\n", year, a.Title, a.Story, a.Population, a.CPI, a.IDRPerKRM, a.Events, len(a.Down))
	}
	cp, err := e.SaveCheckpoint()
	if err != nil {
		return err
	}
	for path, content := range map[string][]byte{filepath.Join(*dir, "present.gz"): cp, filepath.Join(*dir, "chronicle.md"): []byte(brief.String())} {
		if err = os.WriteFile(path, content, 0644); err != nil {
			return err
		}
	}
	if err = os.MkdirAll(*web, 0755); err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]any{
		"years":    history,
		"calendar": sim.CalendarRules(),
		"currency": map[string]any{
			"code":              p.World.Currency.Code,
			"reference_fiat":    worldpack.CanonicalReferenceFiat,
			"base_idr_per_krm":  p.World.Currency.EffectiveBaseIDRPerKRM(),
			"floor_idr_per_krm": p.World.Currency.EffectiveFloorIDRPerKRM(),
		},
		"seed": p.World.DefaultSeed,
		"tick": sim.PresentTick,
	})
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(*web, "chronicle.json"), payload, 0644); err != nil {
		return err
	}
	fmt.Printf("50 years · %d elapsed days · %s · %d bytes · %s\n", sim.PresentTick-sim.WarTick, e.StateHash(), len(cp), time.Since(start))
	return nil
}
