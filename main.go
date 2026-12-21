// Command reterminal serves a read-only, landscape homelab dashboard.
package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"
)

//go:embed dashboard.html
var html string
var page = template.Must(template.New("home").Parse(html))
var env = os.Getenv
var client = http.Client{Timeout: 6 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}

type Item struct{ Title, Detail, When string }
type Column struct {
	Name, Caption, Message string
	Items                  []Item
}
type Disk struct {
	Label, Free, Total string
	Used               int
}
type Board struct {
	Weekday, Today          string
	Weather                 *Weather
	Stamp, Storage, Warning string
	Demo                    bool
	Disks                   []Disk
	Columns                 []Column
	Markets                 []Quote
	MarketTime              string
	Services                []Service
	MoreServices            int
	ServiceNote             string
}

func get(service, path string, target any) error {
	base := strings.TrimRight(env(service+"_URL"), "/")
	key, header := env(service+"_KEY"), "X-Api-Key"
	if service == "PLEX" {
		key, header = env("PLEX_TOKEN"), "X-Plex-Token"
	}
	if base == "" && key == "" {
		return errors.New("Not configured")
	}
	if base == "" || key == "" {
		return errors.New("Check URL and credentials")
	}
	req, err := http.NewRequest("GET", base+path, nil)
	if err != nil || req.URL.Host == "" || (req.URL.Scheme != "http" && req.URL.Scheme != "https") || req.URL.User != nil {
		return errors.New("Invalid base URL")
	}
	req.Header.Set(header, key)
	req.Header.Set("Accept", "application/json")
	if service == "PLEX" {
		req.Header.Set("X-Plex-Client-Identifier", "reterminal-homelab")
		req.Header.Set("X-Plex-Product", "Homelab")
		req.Header.Set("X-Plex-Version", "1.0")
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("Server unreachable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(target) != nil {
		return errors.New("Invalid response")
	}
	return nil
}

func date(t time.Time) string {
	if t.IsZero() || t.Unix() <= 0 {
		return "—"
	}
	return t.Local().Format("Jan 2 · 3:04 PM")
}

// Rows is how many entries fit in each Plex column.
const Rows = 6

// plexSections finds the first movie and TV library unless PLEX_SECTION or
// PLEX_TV_SECTION name one.
func plexSections() (movies, shows string, err error) {
	movies, shows = env("PLEX_SECTION"), env("PLEX_TV_SECTION")
	if movies != "" && shows != "" {
		return movies, shows, nil
	}
	var libs struct {
		MediaContainer struct{ Directory []struct{ Key, Type string } }
	}
	if err := get("PLEX", "/library/sections", &libs); err != nil {
		return "", "", err
	}
	for _, s := range libs.MediaContainer.Directory {
		if s.Type == "movie" && movies == "" {
			movies = s.Key
		}
		if s.Type == "show" && shows == "" {
			shows = s.Key
		}
	}
	return movies, shows, nil
}

type plexItem struct {
	Title, GrandparentTitle  string
	Year, ParentIndex, Index int
	AddedAt                  int64
}

func plexRecent(section string, kind, size int) ([]plexItem, error) {
	var data struct {
		MediaContainer struct{ Metadata []plexItem }
	}
	path := fmt.Sprintf("/library/sections/%s/all?type=%d&sort=addedAt%%3Adesc&X-Plex-Container-Start=0&X-Plex-Container-Size=%d", url.PathEscape(section), kind, size)
	if err := get("PLEX", path, &data); err != nil {
		return nil, err
	}
	return data.MediaContainer.Metadata, nil
}

func plexMovies(section string) ([]Item, error) {
	if section == "" {
		return nil, errors.New("No movie library found")
	}
	list, err := plexRecent(section, 1, Rows)
	var items []Item
	for _, m := range list {
		year := ""
		if m.Year > 0 {
			year = strconv.Itoa(m.Year)
		}
		items = append(items, Item{m.Title, year, date(time.Unix(m.AddedAt, 0))})
	}
	return items[:min(Rows, len(items))], err
}

// plexShows lists recently added episodes grouped by show, so a season pack
// takes one row instead of the whole column.
func plexShows(section string) ([]Item, error) {
	if section == "" {
		return nil, errors.New("No TV library found")
	}
	list, err := plexRecent(section, 4, 60)
	var items []Item
	var latest []string // newest episode label per row
	var count []int
	index := map[string]int{}
	for _, e := range list {
		show := e.GrandparentTitle
		if show == "" {
			show = e.Title
		}
		if i, seen := index[show]; seen {
			count[i]++
			continue
		}
		if len(items) == Rows {
			continue
		}
		index[show] = len(items)
		latest = append(latest, fmt.Sprintf("S%02dE%02d", e.ParentIndex, e.Index))
		count = append(count, 1)
		items = append(items, Item{show, "", date(time.Unix(e.AddedAt, 0))})
	}
	for i := range items {
		items[i].Detail = latest[i]
		if count[i] > 1 {
			items[i].Detail += fmt.Sprintf(" + %d more", count[i]-1)
		}
	}
	return items, err
}

func size(n int64) string {
	if n >= 1<<40 {
		return fmt.Sprintf("%.1f TiB", float64(n)/(1<<40))
	}
	return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
}

func storage() ([]Disk, string, string) {
	service := strings.ToUpper(env("DISK_SOURCE"))
	if service == "" {
		service = "RADARR"
		if env("RADARR_URL") == "" {
			service = "SONARR"
		}
	}
	if service != "RADARR" && service != "SONARR" {
		return nil, "", "Check DISK_SOURCE"
	}
	var data []struct {
		Path                  string
		FreeSpace, TotalSpace int64
	}
	if err := get(service, "/api/v3/diskspace", &data); err != nil {
		return nil, service, err.Error()
	}
	var disks []Disk
	paths := strings.Split(env("DISK_PATHS"), ",")
	for _, d := range data {
		if d.TotalSpace <= 0 || d.FreeSpace < 0 || d.FreeSpace > d.TotalSpace {
			continue
		}
		if paths[0] != "" && !slices.Contains(paths, d.Path) {
			continue
		}
		used := int(100*float64(d.TotalSpace-d.FreeSpace)/float64(d.TotalSpace) + 0.5)
		disks = append(disks, Disk{d.Path, size(d.FreeSpace), size(d.TotalSpace), used})
	}
	slices.SortStableFunc(disks, func(a, b Disk) int { return b.Used - a.Used })
	if len(disks) == 0 {
		return nil, service, "No matching volumes"
	}
	return disks[:min(3, len(disks))], service, ""
}

func collect() Board {
	now := time.Now()
	b := Board{Weekday: now.Format("Monday"), Today: now.Format("January 2"), Stamp: now.Format("3:04 PM MST"), Columns: []Column{
		{Name: "Movies", Caption: "Recently added to Plex"},
		{Name: "TV", Caption: "New episodes on Plex"},
	}}
	if env("MODE") != "live" {
		b.Demo = true
		demo(&b)
		return b
	}
	var wg sync.WaitGroup
	run := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }
	run(func() { b.Weather = weather() })
	run(func() { b.Markets, b.MarketTime = markets() })
	run(func() { b.Services, b.MoreServices, b.ServiceNote = services() })
	run(func() { b.Disks, b.Storage, b.Warning = storage() })
	run(func() {
		movies, shows, err := plexSections()
		fill := func(c *Column, items []Item, err error) {
			switch {
			case err != nil && len(items) == 0:
				c.Message = err.Error()
			case len(items) == 0:
				c.Message = "Nothing added recently"
			default:
				c.Items = items
			}
		}
		if err != nil {
			fill(&b.Columns[0], nil, err)
			fill(&b.Columns[1], nil, err)
			return
		}
		var inner sync.WaitGroup
		inner.Add(2)
		go func() { defer inner.Done(); items, err := plexMovies(movies); fill(&b.Columns[0], items, err) }()
		go func() { defer inner.Done(); items, err := plexShows(shows); fill(&b.Columns[1], items, err) }()
		inner.Wait()
	})
	wg.Wait()
	return b
}

// Cache one completed snapshot. Independent source errors stay visible on screen.
var mu sync.Mutex
var cached Board
var next time.Time

func dashboard(w http.ResponseWriter, r *http.Request) {
	mu.Lock()
	if time.Now().After(next) {
		cached = collect()
		next = time.Now().Add(time.Minute)
	}
	b := cached
	mu.Unlock()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := page.Execute(w, b); err != nil {
		log.Print(err)
	}
}
func main() {
	snapshot := flag.Bool("preview", false, "write a standalone sample HTML page and exit")
	flag.Parse()
	if *snapshot {
		os.Setenv("MODE", "demo")
		if err := page.Execute(os.Stdout, collect()); err != nil {
			log.Fatal(err)
		}
		return
	}

	if v := env("MODE"); v != "" && v != "demo" && v != "live" {
		log.Fatal("MODE must be demo or live")
	}
	addr := env("LISTEN")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", dashboard)
	log.Printf("Dashboard listening on %s", addr)
	log.Fatal((&http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second}).ListenAndServe())
}
