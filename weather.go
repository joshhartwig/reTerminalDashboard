package main

import (
	"encoding/json"
	"io"
	"net/url"
	"strconv"
	"time"
)

type Weather struct {
	Temp, High, Low, Chance float64
	Unit, Condition, Icon   string
}

func condition(code int, day bool) (string, string) {
	switch code {
	case 0, 1:
		if !day {
			return "Clear night", "moon"
		}
		if code == 1 {
			return "Mostly clear", "sun"
		}
		return "Clear", "sun"
	case 2:
		return "Partly cloudy", "partly"
	case 3:
		return "Overcast", "cloud"
	case 45, 48:
		return "Fog", "fog"
	case 51, 53, 55:
		return "Drizzle", "rain"
	case 56, 57, 66, 67:
		return "Freezing rain", "rain"
	case 61, 63, 65, 80, 81, 82:
		return "Rain", "rain"
	case 71, 73, 75, 77, 85, 86:
		return "Snow", "snow"
	case 95, 96, 99:
		return "Thunderstorms", "storm"
	}
	return "", ""
}

func weather() *Weather {
	lat, lon := env("WEATHER_LAT"), env("WEATHER_LON")
	if lat == "" && lon == "" {
		return nil
	}
	unavailable := &Weather{}
	for _, s := range []string{lat, lon} {
		if _, err := strconv.ParseFloat(s, 64); err != nil {
			return unavailable
		}
	}
	unit, symbol := "fahrenheit", "F"
	if env("WEATHER_UNIT") == "C" {
		unit, symbol = "celsius", "C"
	}
	zone := env("TZ")
	if zone == "" || zone == "Local" {
		zone = "auto"
	}
	q := url.Values{"latitude": {lat}, "longitude": {lon}, "timezone": {zone}, "temperature_unit": {unit}, "forecast_days": {"1"}, "current": {"temperature_2m,weather_code,is_day"}, "daily": {"temperature_2m_max,temperature_2m_min,precipitation_probability_max"}}
	resp, err := client.Get("https://api.open-meteo.com/v1/forecast?" + q.Encode())
	if err != nil {
		return unavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return unavailable
	}
	var data struct {
		Timezone string
		Current  struct {
			Temp *float64 `json:"temperature_2m"`
			Code *int     `json:"weather_code"`
			Day  int      `json:"is_day"`
		}
		Daily struct {
			Time   []string
			High   []*float64 `json:"temperature_2m_max"`
			Low    []*float64 `json:"temperature_2m_min"`
			Chance []*float64 `json:"precipitation_probability_max"`
		}
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&data) != nil {
		return unavailable
	}
	c, d := data.Current, data.Daily
	if c.Temp == nil || c.Code == nil || len(d.Time) != 1 || len(d.High) != 1 || len(d.Low) != 1 || len(d.Chance) != 1 || d.High[0] == nil || d.Low[0] == nil || d.Chance[0] == nil {
		return unavailable
	}
	loc, err := time.LoadLocation(data.Timezone)
	if err != nil || d.Time[0] != time.Now().In(loc).Format(time.DateOnly) {
		return unavailable
	}
	label, icon := condition(*c.Code, c.Day == 1)
	if icon == "" {
		return unavailable
	}
	return &Weather{*c.Temp, *d.High[0], *d.Low[0], *d.Chance[0], symbol, label, icon}
}
