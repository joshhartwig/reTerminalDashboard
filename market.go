package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Quote is one market tile. Line is an SVG polyline in a 100×30 box and Base
// is the y position of the previous close.
type Quote struct {
	Label, Price, Change, Percent, Line, Error string
	Base                                       float64
	Up                                         bool
}

// quoteURL is a variable so tests can point it elsewhere.
var quoteURL = "https://query1.finance.yahoo.com/v8/finance/chart/"

type chart struct {
	Chart struct {
		Result []struct {
			Meta struct {
				Price                float64 `json:"regularMarketPrice"`
				Previous             float64 `json:"previousClose"`
				ChartPrevious        float64 `json:"chartPreviousClose"`
				Time                 int64   `json:"regularMarketTime"`
				CurrentTradingPeriod struct {
					Regular struct{ Start, End int64 }
				}
			}
			Timestamp  []int64
			Indicators struct {
				Quote []struct{ Close []*float64 }
			}
		}
		Error *struct{ Description string }
	}
}

// commas formats 49771.59 as "49,771.59".
func commas(v float64) string {
	s := fmt.Sprintf("%.2f", math.Abs(v))
	whole, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	sign := ""
	if v < 0 {
		sign = "-"
	}
	return sign + b.String() + "." + frac
}

// spark scales prices into the 100×30 box, placing points by time within the
// regular session so a half-finished day draws half a line.
func spark(ts []int64, closes []*float64, start, end int64, prev float64) (string, float64) {
	lo, hi := prev, prev
	for _, c := range closes {
		if c != nil {
			lo, hi = min(lo, *c), max(hi, *c)
		}
	}
	if hi == lo {
		hi = lo + 1
	}
	y := func(v float64) float64 { return 28 - 26*(v-lo)/(hi-lo) }
	var pts []string
	for i, c := range closes {
		if c == nil || i >= len(ts) {
			continue
		}
		x := float64(i) * 100 / float64(max(1, len(closes)-1))
		if end > start {
			x = max(0, min(100, float64(ts[i]-start)*100/float64(end-start)))
		}
		pts = append(pts, fmt.Sprintf("%.1f,%.1f", x, y(*c)))
	}
	return strings.Join(pts, " "), math.Round(y(prev)*10) / 10
}

func quote(symbol string) (Quote, time.Time, error) {
	req, _ := http.NewRequest("GET", quoteURL+url.PathEscape(symbol)+"?range=1d&interval=5m&includePrePost=false", nil)
	// Yahoo rejects Go's default user agent.
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; reterminal-dashboard)")
	resp, err := client.Do(req)
	if err != nil {
		return Quote{}, time.Time{}, errors.New("Unreachable")
	}
	defer resp.Body.Close()
	var data chart
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&data) != nil {
		return Quote{}, time.Time{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode == 404 || (data.Chart.Error != nil && len(data.Chart.Result) == 0) {
		return Quote{}, time.Time{}, errors.New("Unknown symbol")
	}
	if resp.StatusCode != 200 || len(data.Chart.Result) == 0 {
		return Quote{}, time.Time{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	r := data.Chart.Result[0]
	m := r.Meta
	prev := m.Previous
	if prev <= 0 {
		prev = m.ChartPrevious
	}
	if m.Price <= 0 || prev <= 0 {
		return Quote{}, time.Time{}, errors.New("No price")
	}
	change := m.Price - prev
	q := Quote{Price: commas(m.Price), Change: commas(change), Percent: fmt.Sprintf("%.2f%%", math.Abs(100*change/prev)), Up: change >= 0}
	if q.Up {
		q.Change = "+" + q.Change
	}
	if len(r.Indicators.Quote) > 0 {
		period := m.CurrentTradingPeriod.Regular
		q.Line, q.Base = spark(r.Timestamp, r.Indicators.Quote[0].Close, period.Start, period.End, prev)
	}
	return q, time.Unix(m.Time, 0), nil
}

// markets reads MARKETS, a comma-separated list of Yahoo symbols with optional
// labels, such as "^DJI=Dow,^IXIC=Nasdaq,COF,GOOGL". Quotes are delayed and
// the source is unofficial, so each tile fails independently.
func markets() ([]Quote, string) {
	var list []Quote
	var symbols []string
	for _, entry := range strings.Split(env("MARKETS"), ",") {
		symbol, label, _ := strings.Cut(strings.TrimSpace(entry), "=")
		if symbol == "" {
			continue
		}
		if label == "" {
			label = strings.TrimPrefix(symbol, "^")
		}
		symbols = append(symbols, symbol)
		list = append(list, Quote{Label: label})
		if len(list) == 5 {
			break
		}
	}
	var latest time.Time
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i, symbol := range symbols {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q, at, err := quote(symbol)
			q.Label = list[i].Label
			if err != nil {
				q.Error = err.Error()
			}
			mu.Lock()
			list[i] = q
			if at.After(latest) {
				latest = at
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	if latest.IsZero() {
		return list, ""
	}
	return list, "As of " + latest.Local().Format("Mon 3:04 PM")
}
