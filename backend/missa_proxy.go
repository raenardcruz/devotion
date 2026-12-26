package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	defaultDivinumOfficiumURL = "http://divinum-officium:8080"
	defaultMissaVersion       = "Rubrics 1960 - 1960"
	defaultMissaLang2         = "English"
	missaCacheTTL             = 24 * time.Hour
)

var missaHTTPClient = &http.Client{
	Timeout: 20 * time.Second,
}

// normalizeMissaDate converts "today", "", "YYYY-MM-DD", or "MM-DD-YYYY" into
// the MM-DD-YYYY format expected by Divinum Officium's missa.pl.
func normalizeMissaDate(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "today") {
		return time.Now().Format("01-02-2006"), nil
	}

	if t, err := time.Parse("2006-01-02", trimmed); err == nil {
		return t.Format("01-02-2006"), nil
	}

	if t, err := time.Parse("01-02-2006", trimmed); err == nil {
		return t.Format("01-02-2006"), nil
	}

	if t, err := time.Parse("1-2-2006", trimmed); err == nil {
		return t.Format("01-02-2006"), nil
	}

	return "", fmt.Errorf("invalid date format %q: use MM-DD-YYYY or YYYY-MM-DD", raw)
}

func getDivinumOfficiumBaseURL() string {
	base := strings.TrimSpace(os.Getenv("DIVINUM_OFFICIUM_URL"))
	if base == "" {
		return defaultDivinumOfficiumURL
	}
	return strings.TrimRight(base, "/")
}

func fetchMissaFromUpstream(ctx context.Context, baseURL, divinumDate, version, lang2 string) (string, error) {
	form := url.Values{}
	form.Set("command", "praySancta Missa")
	form.Set("date", divinumDate)
	form.Set("version", version)
	form.Set("lang2", lang2)

	endpoint := strings.TrimRight(baseURL, "/") + "/cgi-bin/missa/missa.pl"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("failed to build Divinum Officium request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Devotion-API/1.0")

	resp, err := missaHTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to reach self-hosted Divinum Officium at %s: %w", endpoint, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20)) // 10 MiB safety cap
	if err != nil {
		return "", fmt.Errorf("failed to read Divinum Officium response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("Divinum Officium returned HTTP %d", resp.StatusCode)
	}

	return string(body), nil
}

// missaProxyHandler proxies Sancta Missa HTML requests to the self-hosted
// Divinum Officium sidecar container and caches responses in Redis for 24h.
func missaProxyHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	q := r.URL.Query()
	divinumDate, err := normalizeMissaDate(q.Get("date"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	version := strings.TrimSpace(q.Get("version"))
	if version == "" {
		version = defaultMissaVersion
	}

	lang2 := strings.TrimSpace(q.Get("lang2"))
	if lang2 == "" {
		lang2 = defaultMissaLang2
	}

	ctx := r.Context()
	cacheKey := fmt.Sprintf("missa:%s:%s:%s", divinumDate, version, lang2)

	if redisClient != nil {
		if cached, err := redisClient.Get(ctx, cacheKey).Result(); err == nil && cached != "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "public, max-age=86400")
			w.Header().Set("X-Missa-Cache", "HIT")
			if r.Method == http.MethodGet {
				_, _ = w.Write([]byte(cached))
			}
			return
		}
	}

	html, err := fetchMissaFromUpstream(ctx, getDivinumOfficiumBaseURL(), divinumDate, version, lang2)
	if err != nil {
		log.Printf("[missaProxyHandler] Error fetching %s: %v", divinumDate, err)
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}

	if redisClient != nil {
		if err := redisClient.Set(ctx, cacheKey, html, missaCacheTTL).Err(); err != nil {
			log.Printf("[missaProxyHandler] Warning: failed to cache %s: %v", cacheKey, err)
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("X-Missa-Cache", "MISS")
	if r.Method == http.MethodGet {
		_, _ = w.Write([]byte(html))
	}
}
