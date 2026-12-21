package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type mock func(*http.Request) (*http.Response, error)

func (m mock) RoundTrip(r *http.Request) (*http.Response, error) { return m(r) }

func TestLive(t *testing.T) {
	t.Setenv("WEATHER_LAT", "")
	t.Setenv("WEATHER_LON", "")
	t.Setenv("MODE", "live")
	for k, v := range map[string]string{
		"PLEX_URL": "http://plex", "PLEX_TOKEN": "plex-secret", "PLEX_SECTION": "", "PLEX_TV_SECTION": "",
		"RADARR_URL": "http://radarr", "RADARR_KEY": "arr-secret", "DISK_SOURCE": "RADARR", "DISK_PATHS": "",
		"DOCKER_HOSTS": "http://dock-a:2375, tcp://dock-b:2375", "SERVICES": "radarr=Radarr,sonarr=Sonarr,plex=Plex,bazarr,ghost",
		"MARKETS": "^DJI=Dow,COF,NOPE",
	} {
		t.Setenv(k, v)
	}
	old := client.Transport
	defer func() { client.Transport = old }()
	client.Transport = mock(func(r *http.Request) (*http.Response, error) {
		body, status := "", 200
		if r.Method != "GET" || strings.Contains(r.URL.String(), "secret") {
			t.Error("unsafe request")
		}
		switch r.URL.Host {
		case "plex":
			if r.Header.Get("X-Plex-Token") != "plex-secret" {
				t.Error("missing Plex token")
			}
		case "radarr":
			if r.Header.Get("X-Api-Key") != "arr-secret" {
				t.Error("missing arr key")
			}
		}
		switch r.URL.Host + r.URL.Path {
		case "plex/library/sections":
			body = `{"MediaContainer":{"Directory":[{"type":"show","key":"1"},{"type":"movie","key":"7"}]}}`
		case "plex/library/sections/7/all":
			if r.URL.Query().Get("sort") != "addedAt:desc" || r.URL.Query().Get("type") != "1" {
				t.Error("Plex movie query", r.URL.RawQuery)
			}
			body = `{"MediaContainer":{"Metadata":[{"title":"Movie <a>","year":2022,"addedAt":1735712222}]}}`
		case "plex/library/sections/1/all":
			body = `{"MediaContainer":{"Metadata":[
				{"grandparentTitle":"Silo","parentIndex":2,"index":4,"addedAt":1735712222},
				{"grandparentTitle":"Silo","parentIndex":2,"index":3,"addedAt":1735712200},
				{"grandparentTitle":"Andor","parentIndex":1,"index":8,"addedAt":1735700000}]}}`
		case "radarr/api/v3/diskspace":
			body = `[{"path":"/empty","totalSpace":0},{"path":"/tv","freeSpace":40,"totalSpace":100},{"path":"/media","freeSpace":10,"totalSpace":100}]`
		case "dock-a:2375/containers/json":
			body = `[{"Names":["/radarr"],"State":"running","Status":"Up 3 days (healthy)"},
				{"Names":["/sonarr"],"State":"running","Status":"Up 2 hours (unhealthy)"},
				{"Names":["/plex"],"State":"exited","Status":"Exited (137) 5 minutes ago"}]`
		case "dock-b:2375/containers/json":
			body = `[{"Names":["/plex"],"State":"running","Status":"Up 2 weeks"},{"Names":["/bazarr"],"State":"running","Status":"Up 1 second (health: starting)"}]`
		case "query1.finance.yahoo.com/v8/finance/chart/^DJI", "query1.finance.yahoo.com/v8/finance/chart/COF":
			if r.Header.Get("User-Agent") == "" {
				t.Error("missing user agent")
			}
			body = `{"chart":{"result":[{"meta":{"regularMarketPrice":49771.59,"previousClose":49574.63,"regularMarketTime":1797886800,
				"currentTradingPeriod":{"regular":{"start":100,"end":200}}},"timestamp":[100,150],
				"indicators":{"quote":[{"close":[49600,null]}]}}],"error":null}}`
			if strings.HasSuffix(r.URL.Path, "COF") {
				body = strings.NewReplacer("49771.59", "200", "49574.63", "210").Replace(body)
			}
		case "query1.finance.yahoo.com/v8/finance/chart/NOPE":
			status, body = 404, `{"chart":{"result":null,"error":{"code":"Not Found","description":"No data found"}}}`
		default:
			t.Error("unexpected endpoint", r.URL)
			body = "{}"
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	b := collect()
	if b.Demo || len(b.Disks) != 2 || b.Disks[0].Used != 90 {
		t.Fatalf("storage: %+v", b)
	}
	want := []Service{{"Radarr", "Healthy", "3 days", "ok"}, {"Sonarr", "Unhealthy", "2 hours", "bad"}, {"Plex", "Running", "2 weeks", "idle"}, {"bazarr", "Starting", "1 second", "warn"}, {"ghost", "Missing", "no container", "bad"}}
	if len(b.Services) != len(want) {
		t.Fatalf("services: %+v", b.Services)
	}
	for i := range want {
		if b.Services[i] != want[i] {
			t.Errorf("service %d: got %+v want %+v", i, b.Services[i], want[i])
		}
	}
	if q := b.Markets; len(q) != 3 || q[0].Price != "49,771.59" || q[0].Change != "+196.96" || q[0].Percent != "0.40%" || !q[0].Up ||
		q[0].Line != "0.0,2.0" || q[0].Base != 28 || q[1].Up || q[1].Change != "-10.00" || q[2].Error != "Unknown symbol" {
		t.Fatalf("markets: %+v", q)
	}
	if got := b.Columns[1].Items; len(got) != 2 || got[0].Title != "Silo" || got[0].Detail != "S02E04 + 1 more" || got[1].Detail != "S01E08" {
		t.Fatalf("shows: %+v", got)
	}
	var buf bytes.Buffer
	if err := page.Execute(&buf, b); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Movie &lt;a&gt;", "Silo", "width:90%", "49,771.59", "Unknown symbol", "Unhealthy", "2 up · 2 down"} {
		if !strings.Contains(buf.String(), want) {
			t.Error("missing", want)
		}
	}
	for _, avoid := range []string{"secret", "ZgotmplZ", "SAMPLE DATA"} {
		if strings.Contains(buf.String(), avoid) {
			t.Error("unexpected", avoid)
		}
	}

	// One failing source must not take down the others.
	t.Setenv("RADARR_KEY", "")
	t.Setenv("PLEX_SECTION", "7")
	t.Setenv("DOCKER_HOSTS", "http://dock-a:2375,http://down:2375")
	t.Setenv("SERVICES", "radarr,sonarr")
	client.Transport = mock(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "down:2375" {
			return nil, io.ErrUnexpectedEOF
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`[{"Names":["/radarr"],"State":"running","Status":"Up 3 days (healthy)"}]`))}, nil
	})
	t.Setenv("MARKETS", "")
	t.Setenv("PLEX_URL", "")
	t.Setenv("PLEX_TOKEN", "")
	b = collect()
	if b.Warning == "" || b.Columns[0].Message == "" || b.Markets != nil || b.ServiceNote == "" || b.Services[0].State != "Healthy" || b.Services[1].State != "Unknown" {
		t.Fatalf("partial failure not isolated: %+v", b)
	}
}

func TestClassify(t *testing.T) {
	for status, want := range map[string]string{"Exited (1) 3 hours ago": "exit 1 · 3 hours ago", "Exited (0) About a minute ago": "exit 0 · About a minute ago"} {
		if s := classify("x", container{State: "exited", Status: status}); s.Detail != want || s.Level != "bad" {
			t.Errorf("%q: %+v", status, s)
		}
	}
	if s := classify("x", container{State: "restarting", Status: "Restarting (1) 2 seconds ago"}); s.State != "Restarting" {
		t.Error(s)
	}
}

func TestDemo(t *testing.T) {
	t.Setenv("MODE", "demo")
	next = time.Time{}
	w := httptest.NewRecorder()
	dashboard(w, httptest.NewRequest("GET", "/", nil))
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "SAMPLE DATA") || strings.Count(body, `class="entry"`) != 12 || strings.Count(body, `class="tile"`) != 5 || strings.Count(body, `class="svc `) != 10 {
		t.Fatal("sample response")
	}
}

func TestWeather(t *testing.T) {
	t.Setenv("WEATHER_LAT", "41.88")
	t.Setenv("WEATHER_LON", "-87.63")
	t.Setenv("WEATHER_UNIT", "C")
	t.Setenv("TZ", "UTC")
	old := client.Transport
	defer func() { client.Transport = old }()
	body := `{"timezone":"UTC","current":{"temperature_2m":0,"weather_code":71,"is_day":1},"daily":{"time":["` + time.Now().UTC().Format(time.DateOnly) + `"],"temperature_2m_max":[2],"temperature_2m_min":[-5],"precipitation_probability_max":[80]}}`
	client.Transport = mock(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		if q.Get("forecast_days") != "1" || q.Get("temperature_unit") != "celsius" || q.Get("timezone") != "UTC" {
			t.Error(q)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	if w := weather(); w == nil || *w != (Weather{0, 2, -5, 80, "C", "Snow", "snow"}) {
		t.Fatal(w)
	}
	body = strings.Replace(body, "[80]", "[null]", 1)
	if w := weather(); w == nil || w.Icon != "" {
		t.Fatal("missing probability should be unavailable")
	}
}
