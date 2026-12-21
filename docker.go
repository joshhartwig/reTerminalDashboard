package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// Service is one container's status. Level drives the styling: ok (passing
// healthcheck), idle (running without a healthcheck), warn, or bad.
type Service struct{ Name, State, Detail, Level string }

type container struct {
	Names         []string
	State, Status string
}

// containers lists every container on one Docker endpoint. Accepted forms are
// unix:///var/run/docker.sock, tcp://host:2375 and http(s)://host:port, which
// is how a docker-socket-proxy is usually reached.
func containers(endpoint string) ([]container, error) {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil {
		return nil, errors.New("Invalid Docker host")
	}
	c, base := &client, ""
	switch u.Scheme {
	case "unix":
		path := u.Path
		c = &http.Client{Timeout: client.Timeout, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", path)
		}}}
		base = "http://docker"
	case "tcp":
		base = "http://" + u.Host
	case "http", "https":
		base = strings.TrimRight(u.String(), "/")
	}
	if base == "" || (u.Scheme != "unix" && u.Host == "") || u.User != nil {
		return nil, errors.New("Invalid Docker host")
	}
	resp, err := c.Get(base + "/containers/json?all=true")
	if err != nil {
		return nil, errors.New("Docker unreachable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("Docker HTTP " + resp.Status)
	}
	var list []container
	if json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&list) != nil {
		return nil, errors.New("Invalid Docker response")
	}
	return list, nil
}

// classify turns Docker's State and human-readable Status into a row. Docker
// reports healthcheck results only inside Status, e.g. "Up 2 hours (healthy)".
func classify(name string, c container) Service {
	s := Service{Name: name, Detail: c.Status}
	switch c.State {
	case "running":
		up := strings.TrimPrefix(c.Status, "Up ")
		if i := strings.Index(up, " ("); i >= 0 {
			up = up[:i]
		}
		s.Detail = up
		switch {
		case strings.Contains(c.Status, "(unhealthy)"):
			s.State, s.Level = "Unhealthy", "bad"
		case strings.Contains(c.Status, "(healthy)"):
			s.State, s.Level = "Healthy", "ok"
		case strings.Contains(c.Status, "starting)"):
			s.State, s.Level = "Starting", "warn"
		default:
			s.State, s.Level = "Running", "idle"
		}
	case "restarting":
		s.State, s.Level = "Restarting", "bad"
	case "paused":
		s.State, s.Level = "Paused", "warn"
	case "created":
		s.State, s.Level = "Created", "warn"
	default:
		s.State, s.Level = "Stopped", "bad"
		// "Exited (1) 3 hours ago" becomes "exit 1 · 3 hours ago".
		if after, ok := strings.CutPrefix(c.Status, "Exited ("); ok {
			if code, ago, ok := strings.Cut(after, ") "); ok {
				s.Detail = "exit " + code + " · " + ago
			}
		}
	}
	return s
}

var rank = map[string]int{"bad": 0, "warn": 1, "idle": 2, "ok": 3}

// MaxServices is how many rows fit in the services column.
const MaxServices = 11

// services reads DOCKER_HOSTS (comma-separated endpoints) and optionally
// SERVICES, a comma-separated list of container names in display order with an
// optional label, such as "radarr=Radarr,sonarr=Sonarr". A blank SERVICES
// shows every container, problems first.
func services() ([]Service, int, string) {
	var hosts []string
	for _, h := range strings.Split(env("DOCKER_HOSTS"), ",") {
		if h = strings.TrimSpace(h); h != "" {
			hosts = append(hosts, h)
		}
	}
	if len(hosts) == 0 {
		return nil, 0, "Not configured"
	}
	found := map[string]container{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var failure error
	for _, h := range hosts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			list, err := containers(h)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failure = err
				return
			}
			for _, c := range list {
				for _, n := range c.Names {
					n = strings.TrimPrefix(n, "/")
					// Prefer a running copy when the same name exists on two hosts.
					if old, dup := found[n]; !dup || old.State != "running" {
						found[n] = c
					}
				}
			}
		}()
	}
	wg.Wait()
	if failure != nil && len(found) == 0 {
		return nil, 0, failure.Error()
	}
	var out []Service
	if want := strings.TrimSpace(env("SERVICES")); want != "" {
		for _, entry := range strings.Split(want, ",") {
			name, label, _ := strings.Cut(strings.TrimSpace(entry), "=")
			if name == "" {
				continue
			}
			if label == "" {
				label = name
			}
			if c, ok := found[name]; ok {
				out = append(out, classify(label, c))
			} else if failure != nil {
				out = append(out, Service{label, "Unknown", "host unreachable", "warn"})
			} else {
				out = append(out, Service{label, "Missing", "no container", "bad"})
			}
		}
	} else {
		for name, c := range found {
			out = append(out, classify(name, c))
		}
		slices.SortFunc(out, func(a, b Service) int {
			if d := rank[a.Level] - rank[b.Level]; d != 0 {
				return d
			}
			return strings.Compare(a.Name, b.Name)
		})
	}
	msg := ""
	if failure != nil {
		msg = "A Docker host is unreachable"
	}
	if len(out) > MaxServices {
		return out[:MaxServices-1], len(out) - (MaxServices - 1), msg
	}
	return out, 0, msg
}

// ServiceSummary is the caption beside the Services heading.
func (b Board) ServiceSummary() string {
	if len(b.Services) == 0 {
		return "Docker health"
	}
	healthy, problems := 0, 0
	for _, s := range b.Services {
		switch s.Level {
		case "ok", "idle":
			healthy++
		case "bad":
			problems++
		}
	}
	if b.MoreServices > 0 {
		return fmt.Sprintf("%d shown of %d", len(b.Services), len(b.Services)+b.MoreServices)
	}
	if problems == 0 {
		return fmt.Sprintf("All %d up", healthy)
	}
	return fmt.Sprintf("%d up · %d down", healthy, problems)
}
