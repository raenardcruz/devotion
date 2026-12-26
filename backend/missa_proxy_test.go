package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNormalizeMissaDate(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "iso date", input: "2026-12-26", want: "12-26-2026"},
		{name: "mm-dd-yyyy", input: "12-26-2026", want: "12-26-2026"},
		{name: "single digit month/day", input: "1-5-2026", want: "01-05-2026"},
		{name: "invalid date", input: "not-a-date", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeMissaDate(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got %q", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMissaProxyHandler(t *testing.T) {
	const mockHTML = "<html><body><FORM><TABLE><TR><TD>Sancta Missa</TD></TR></TABLE></FORM></body></html>"

	var gotPath, gotMethod, gotCommand, gotDate, gotVersion, gotLang2 string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		if err := r.ParseForm(); err != nil {
			t.Errorf("failed to parse form: %v", err)
		}
		gotCommand = r.FormValue("command")
		gotDate = r.FormValue("date")
		gotVersion = r.FormValue("version")
		gotLang2 = r.FormValue("lang2")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, mockHTML)
	}))
	defer upstream.Close()

	t.Setenv("DIVINUM_OFFICIUM_URL", upstream.URL)
	prevRedis := redisClient
	redisClient = nil
	defer func() { redisClient = prevRedis }()

	req := httptest.NewRequest(http.MethodGet, "/api/missa?date=2026-12-26", nil)
	rec := httptest.NewRecorder()

	missaProxyHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	if gotPath != "/cgi-bin/missa/missa.pl" || gotMethod != http.MethodPost {
		t.Fatalf("upstream request = %s %s, want POST /cgi-bin/missa/missa.pl", gotMethod, gotPath)
	}
	if gotCommand != "praySancta Missa" || gotDate != "12-26-2026" || gotVersion != defaultMissaVersion || gotLang2 != defaultMissaLang2 {
		t.Fatalf("unexpected form params: command=%q date=%q version=%q lang2=%q", gotCommand, gotDate, gotVersion, gotLang2)
	}
	if !strings.Contains(rec.Body.String(), "Sancta Missa") {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
	if rec.Header().Get("X-Missa-Cache") != "MISS" {
		t.Fatalf("X-Missa-Cache = %q, want MISS", rec.Header().Get("X-Missa-Cache"))
	}
}

func TestMissaProxyHandlerInvalidDate(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/missa?date=bad", nil)
	rec := httptest.NewRecorder()

	missaProxyHandler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestMissaProxyHandlerUpstreamError(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer upstream.Close()

	t.Setenv("DIVINUM_OFFICIUM_URL", upstream.URL)
	prevRedis := redisClient
	redisClient = nil
	defer func() { redisClient = prevRedis }()

	req := httptest.NewRequest(http.MethodGet, "/api/missa?date=12-26-2026", nil)
	rec := httptest.NewRecorder()

	missaProxyHandler(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
}
