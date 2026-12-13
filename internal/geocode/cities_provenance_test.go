package geocode

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type provenance struct {
	Dataset        string `json:"dataset"`
	Version        string `json:"version"`
	URL            string `json:"url"`
	ArchiveSha256  string `json:"archiveSha256"`
	License        string `json:"license"`
	Generator      string `json:"generatorCommand"`
	Threshold      string `json:"threshold"`
	RowCount       int    `json:"rowCount"`
	CitiesGoSha256 string `json:"citiesGoSha256"`
}

// TestCitiesMatchProvenance fails when cities.go is edited by hand or the
// provenance record drifts: the generated file's digest and row count must
// match cities_provenance.json, and the record must name its source.
func TestCitiesMatchProvenance(t *testing.T) {
	raw, err := os.ReadFile("cities_provenance.json")
	if err != nil {
		t.Fatal(err)
	}
	var p provenance
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("cities.go")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(src)
	if got := hex.EncodeToString(sum[:]); got != p.CitiesGoSha256 {
		t.Errorf("cities.go sha256 = %s, provenance has %s: regenerate with tools/geocode/gen_cities.py, do not hand edit", got, p.CitiesGoSha256)
	}
	if len(bundledCities) != p.RowCount {
		t.Errorf("bundledCities has %d rows, provenance has %d", len(bundledCities), p.RowCount)
	}
	for name, v := range map[string]string{
		"dataset": p.Dataset, "version": p.Version, "url": p.URL, "archiveSha256": p.ArchiveSha256,
		"license": p.License, "generatorCommand": p.Generator, "threshold": p.Threshold,
	} {
		if strings.TrimSpace(v) == "" {
			t.Errorf("provenance field %s is empty", name)
		}
	}
}

func TestReverseSmallerTowns(t *testing.T) {
	g := NewTable()
	for _, c := range []struct {
		lat, lon float64
		want     string
	}{
		{46.8523, -121.7603, "near "}, // near Mount Rainier, resolves to some Washington-area place
		{64.1466, -21.9426, "Reykjavík, Iceland"},
		{-13.5320, -71.9675, "Cusco, Peru"},
	} {
		got, err := g.Reverse(c.lat, c.lon)
		if err != nil || !strings.Contains(got, c.want) {
			t.Errorf("Reverse(%v,%v) = %q, %v; want containing %q", c.lat, c.lon, got, err, c.want)
		}
	}
}
