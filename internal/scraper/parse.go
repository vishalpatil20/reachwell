package scraper

import (
	"bufio"
	"encoding/json"
	"io"
	"net/url"
	"strings"
)

// CompleteAddress holds city and state extracted from complete_address.
type CompleteAddress struct {
	City  string `json:"city"`
	State string `json:"state"`
}

// RawEntry is the JSON Lines object emitted by google-maps-scraper.
type RawEntry struct {
	Title           string          `json:"title"`
	Category        string          `json:"category"`
	Address         string          `json:"address"`
	CompleteAddress CompleteAddress `json:"complete_address"`
	WebSite         string          `json:"web_site"`
	Website         string          `json:"website"`
	Phone           string          `json:"phone"`
	ReviewRating    *float64        `json:"review_rating"`
	ReviewCount     *int            `json:"review_count"`
	Latitude        *float64        `json:"latitude"`
	Longitude       *float64        `json:"longitude"`
	PlaceID         string          `json:"place_id"`
	DataID          string          `json:"data_id"`
	CID             string          `json:"cid"`
}

// Entry is a normalized listing parsed from one JSON Lines record.
type Entry struct {
	PlaceID     string
	DataID      string
	CID         string
	Name        string
	Category    string
	Address     string
	City        string
	State       string
	Phone       string
	Website     string
	WebsiteHost string
	Rating      *float64
	ReviewCount *int
	Latitude    *float64
	Longitude   *float64
}

// ParseJSONL decodes a JSON Lines stream line by line.
// Malformed lines are skipped and counted in badLines.
func ParseJSONL(r io.Reader) ([]Entry, int, error) {
	var entries []Entry
	badLines := 0

	sc := bufio.NewScanner(r)
	// Allow lines up to 4 MiB in case a listing has verbose fields.
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var raw RawEntry
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			badLines++
			continue
		}
		if strings.TrimSpace(raw.Title) == "" {
			badLines++
			continue
		}
		rawSite := strings.TrimSpace(raw.WebSite)
		if rawSite == "" {
			rawSite = strings.TrimSpace(raw.Website)
		}
		normSite, host := NormalizeWebsite(rawSite)
		entries = append(entries, Entry{
			PlaceID:     strings.TrimSpace(raw.PlaceID),
			DataID:      strings.TrimSpace(raw.DataID),
			CID:         strings.TrimSpace(raw.CID),
			Name:        strings.TrimSpace(raw.Title),
			Category:    strings.TrimSpace(raw.Category),
			Address:     strings.TrimSpace(raw.Address),
			City:        strings.TrimSpace(raw.CompleteAddress.City),
			State:       strings.TrimSpace(raw.CompleteAddress.State),
			Phone:       strings.TrimSpace(raw.Phone),
			Website:     normSite,
			WebsiteHost: host,
			Rating:      raw.ReviewRating,
			ReviewCount: raw.ReviewCount,
			Latitude:    raw.Latitude,
			Longitude:   raw.Longitude,
		})
	}
	if err := sc.Err(); err != nil {
		return entries, badLines, err
	}
	return entries, badLines, nil
}

// NormalizeWebsite trims space, prepends https:// when no scheme is present,
// lowercases the host, strips a leading "www.", drops path/query/fragment,
// and returns (normalizedURL, host). Unparseable URLs return ("", "").
func NormalizeWebsite(raw string) (string, string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", ""
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", ""
	}
	host := strings.ToLower(u.Hostname())
	host = strings.TrimPrefix(host, "www.")
	if host == "" || !strings.Contains(host, ".") {
		return "", ""
	}
	return scheme + "://" + host, host
}
