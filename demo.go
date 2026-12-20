package main

import "time"

func demo(b *Board) {
	b.Storage = "Radarr"
	b.Disks = []Disk{{"/movies", "3.2 TiB", "16.0 TiB", 80}, {"/tv", "4.8 TiB", "12.0 TiB", 60}, {"/downloads", "685 GiB", "1.0 TiB", 33}}
	titles := [][]string{
		{"Dune: Part Two", "The Wild Robot", "The Martian", "Arrival", "Ford v Ferrari"},
		{"The Wild Robot", "Dune: Part Two", "The Martian", "Arrival", "Ford v Ferrari"},
		{"Severance", "Silo", "The Bear", "Andor", "Slow Horses"},
	}
	details := [][]string{
		{"2024", "2024", "2015", "2016", "2019"},
		{"WEB 1080p", "BluRay 2160p", "BluRay 1080p", "WEB 2160p", "WEB 1080p"},
		{"S02E04", "S02E03", "S03E01", "S01E08", "S04E02"},
	}
	now := time.Now()
	for i, list := range titles {
		for j, title := range list {
			minutes := []int{18, 62, 175, 525, 1430}[j] + i*7
			if i == 1 && j == 0 {
				minutes = 65
			}
			if i == 1 && j == 1 {
				minutes = 67
			}
			b.Columns[i].Items = append(b.Columns[i].Items, Item{title, details[i][j], date(now.Add(-time.Duration(minutes) * time.Minute))})
		}
	}
}
