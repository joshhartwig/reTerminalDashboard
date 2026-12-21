package main

import (
	"fmt"
	"math"
	"time"
)

func demo(b *Board) {
	now := time.Now()
	ago := func(minutes int) string { return date(now.Add(-time.Duration(minutes) * time.Minute)) }

	b.Weather = &Weather{68, 74, 52, 20, "F", "Partly cloudy", "partly"}
	b.Storage = "Radarr"
	b.Disks = []Disk{{"/movies", "3.2 TiB", "16.0 TiB", 80}, {"/tv", "4.8 TiB", "12.0 TiB", 60}, {"/downloads", "685 GiB", "1.0 TiB", 33}}

	movies := []Item{{"Dune: Part Two", "2024", ""}, {"The Wild Robot", "2024", ""}, {"The Martian", "2015", ""}, {"Arrival", "2016", ""}, {"Ford v Ferrari", "2019", ""}, {"Everything Everywhere All at Once", "2022", ""}}
	shows := []Item{{"Severance", "S02E04", ""}, {"Silo", "S02E03 + 2 more", ""}, {"The Bear", "S03E01", ""}, {"Andor", "S01E08 + 11 more", ""}, {"Slow Horses", "S04E02", ""}, {"Shōgun", "S01E10", ""}}
	for i, minutes := range []int{18, 62, 175, 525, 1430, 2900} {
		movies[i].When, shows[i].When = ago(minutes), ago(minutes+7)
	}
	b.Columns[0].Items, b.Columns[1].Items = movies, shows

	b.Services = []Service{
		{"Sonarr", "Unhealthy", "3 days", "bad"},
		{"Plex", "Healthy", "2 weeks", "ok"},
		{"Radarr", "Healthy", "3 days", "ok"},
		{"Prowlarr", "Healthy", "3 days", "ok"},
		{"qBittorrent", "Healthy", "3 days", "ok"},
		{"Overseerr", "Running", "5 days", "idle"},
		{"Tautulli", "Healthy", "2 weeks", "ok"},
		{"Home Assistant", "Healthy", "6 hours", "ok"},
		{"Pi-hole", "Healthy", "2 weeks", "ok"},
		{"Bazarr", "Stopped", "exit 1 · 2 hours ago", "bad"},
	}

	// Gentle synthetic intraday curves; each ends at the change shown.
	b.MarketTime = "As of " + now.Format("Mon") + " 4:00 PM"
	for i, q := range []struct {
		label         string
		price, change float64
	}{{"Dow", 49771.59, 196.96}, {"Nasdaq", 23452.18, -61.40}, {"S&P 500", 6812.40, 18.75}, {"COF", 231.84, 3.12}, {"GOOGL", 312.07, -2.66}} {
		prev := q.price - q.change
		var ts []int64
		var closes []*float64
		for j := range 79 {
			t := float64(j) / 78
			v := prev + q.change*t + math.Abs(q.change)*0.6*math.Sin(t*9+float64(i))*(1-t)
			ts, closes = append(ts, int64(j)), append(closes, &v)
		}
		line, base := spark(ts, closes, 0, 78, prev)
		quote := Quote{Label: q.label, Price: commas(q.price), Change: commas(q.change), Percent: fmt.Sprintf("%.2f%%", math.Abs(100*q.change/prev)), Up: q.change >= 0, Line: line, Base: base}
		if quote.Up {
			quote.Change = "+" + quote.Change
		}
		b.Markets = append(b.Markets, quote)
	}
}
