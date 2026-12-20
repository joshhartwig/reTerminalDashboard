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
	t.Setenv("MODE", "live")
	for k, v := range map[string]string{"PLEX_URL": "http://plex", "PLEX_TOKEN": "plex-secret", "PLEX_SECTION": "", "RADARR_URL": "http://radarr", "RADARR_KEY": "arr-secret", "SONARR_URL": "http://sonarr", "SONARR_KEY": "arr-secret", "DISK_SOURCE": "RADARR", "DISK_PATHS": ""} {
		t.Setenv(k, v)
	}
	old := client.Transport
	defer func() { client.Transport = old }()
	client.Transport = mock(func(r *http.Request) (*http.Response, error) {
		body := ""
		if r.Method != "GET" || strings.Contains(r.URL.String(), "secret") {
			t.Error("unsafe request")
		}
		if r.URL.Host == "plex" {
			if r.Header.Get("X-Plex-Token") != "plex-secret" {
				t.Error("missing Plex token")
			}
		} else if r.Header.Get("X-Api-Key") != "arr-secret" {
			t.Error("missing arr key")
		}
		switch r.URL.Host + r.URL.Path {
		case "plex/library/sections":
			body = `{"MediaContainer":{"Directory":[{"type":"show","key":"1"},{"type":"movie","key":"7"}]}}`
		case "plex/library/sections/7/all":
			if r.URL.Query().Get("sort") != "addedAt:desc" {
				t.Error("Plex sort")
			}
			body = `{"MediaContainer":{"Metadata":[{"title":"Movie <a>","year":2022,"addedAt":1735712222}]}}`
		case "radarr/api/v3/history":
			body = `{"records":[{"eventType":"grabbed","sourceTitle":"skip"},{"eventType":"downloadFolderImported","movie":{"title":"Arrival"},"quality":{"quality":{"name":"HDTV"}},"date":"2026-12-01T01:02:03Z"}]}`
		case "sonarr/api/v3/history":
			body = `{"records":[{"eventType":3,"series":{"title":"Silo"},"episode":{"seasonNumber":1,"episodeNumber":9}}]}`
		case "radarr/api/v3/diskspace":
			body = `[{"path":"/empty","totalSpace":0},{"path":"/tv","freeSpace":40,"totalSpace":100},{"path":"/media","freeSpace":10,"totalSpace":100}]`
		default:
			t.Error("unexpected endpoint", r.URL)
			body = "{}"
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	b := collect()
	if b.Demo || len(b.Disks) != 2 || b.Disks[0].Used != 90 {
		t.Fatalf("storage: %+v", b)
	}
	var buf bytes.Buffer
	if err := page.Execute(&buf, b); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Movie &lt;a&gt;", "Silo", "S01E09", "Arrival", "HDTV", "width:90%"} {
		if !strings.Contains(buf.String(), want) {
			t.Error("missing", want)
		}
	}
	for _, avoid := range []string{"secret", "skip", "ZgotmplZ", "SAMPLE DATA"} {
		if strings.Contains(buf.String(), avoid) {
			t.Error("unexpected", avoid)
		}
	}
	t.Setenv("RADARR_KEY", "")
	t.Setenv("PLEX_SECTION", "7")
	b = collect()
	if b.Warning == "" || b.Columns[1].Message == "" || len(b.Columns[0].Items) != 1 || len(b.Columns[2].Items) != 1 {
		t.Fatal("partial failure not isolated")
	}
}

func TestDemo(t *testing.T) {
	t.Setenv("MODE", "demo")
	next = time.Time{}
	w := httptest.NewRecorder()
	dashboard(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "SAMPLE DATA") || strings.Count(w.Body.String(), `class="entry"`) != 15 {
		t.Fatal("sample response")
	}
}
