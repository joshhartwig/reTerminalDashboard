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
	Stamp, Storage, Warning string
	Demo                    bool
	Disks                   []Disk
	Columns                 []Column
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

func plex() ([]Item, error) {
	id := env("PLEX_SECTION")
	if id == "" {
		var libs struct {
			MediaContainer struct{ Directory []struct{ Key, Type string } }
		}
		if err := get("PLEX", "/library/sections", &libs); err != nil {
			return nil, err
		}
		for _, s := range libs.MediaContainer.Directory {
			if s.Type == "movie" {
				id = s.Key
				break
			}
		}
		if id == "" {
			return nil, errors.New("No movie library found")
		}
	}
	var data struct {
		MediaContainer struct {
			Metadata []struct {
				Title   string
				Year    int
				AddedAt int64
			}
		}
	}
	path := "/library/sections/" + url.PathEscape(id) + "/all?sort=addedAt%3Adesc&X-Plex-Container-Start=0&X-Plex-Container-Size=5"
	if err := get("PLEX", path, &data); err != nil {
		return nil, err
	}
	var items []Item
	for _, m := range data.MediaContainer.Metadata {
		year := ""
		if m.Year > 0 {
			year = strconv.Itoa(m.Year)
		}
		items = append(items, Item{m.Title, year, date(time.Unix(m.AddedAt, 0))})
		if len(items) == 5 {
			break
		}
	}
	return items, nil
}

func history(service string) ([]Item, error) {
	var data struct {
		Records []struct {
			EventType     json.RawMessage
			Date          time.Time
			Movie, Series struct{ Title string }
			Episode       *struct{ SeasonNumber, EpisodeNumber int }
			Quality       struct{ Quality struct{ Name string } }
			SourceTitle   string
		}
	}
	path := "/api/v3/history?page=1&pageSize=20&sortKey=date&sortDirection=descending&eventType=3"
	if service == "SONARR" {
		path += "&includeSeries=true&includeEpisode=true"
	} else {
		path += "&includeMovie=true"
	}
	if err := get(service, path, &data); err != nil {
		return nil, err
	}
	var items []Item
	for _, r := range data.Records {
		if string(r.EventType) != "3" && !strings.EqualFold(string(r.EventType), `"downloadFolderImported"`) {
			continue
		}
		title, detail := r.Movie.Title, r.Quality.Quality.Name
		if service == "SONARR" {
			title = r.Series.Title
			if e := r.Episode; e != nil {
				detail = fmt.Sprintf("S%02dE%02d", e.SeasonNumber, e.EpisodeNumber)
			}
		}
		if title == "" {
			title = r.SourceTitle
		}
		items = append(items, Item{title, detail, date(r.Date)})
		if len(items) == 5 {
			break
		}
	}
	return items, nil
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
	b := Board{Stamp: time.Now().Format("Mon, Jan 2  ·  3:04 PM MST"), Columns: []Column{
		{Name: "Plex", Caption: "Recently added movies"},
		{Name: "Radarr", Caption: "Movie imports"},
		{Name: "Sonarr", Caption: "Episode imports"},
	}}
	if env("MODE") != "live" {
		b.Demo = true
		demo(&b)
		return b
	}
	var wg sync.WaitGroup
	for i, load := range []func() ([]Item, error){plex, func() ([]Item, error) { return history("RADARR") }, func() ([]Item, error) { return history("SONARR") }} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := &b.Columns[i]
			result, err := load()
			if err != nil {
				c.Message = err.Error()
			} else if len(result) == 0 {
				c.Message = "No recent items"
			} else {
				c.Items = result
			}
		}()
	}
	b.Disks, b.Storage, b.Warning = storage()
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
