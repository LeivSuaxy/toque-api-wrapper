package qvapay

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestFetchAveragesParsesResponse(t *testing.T) {
	var requests int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		if r.URL.Path != "/p2p/averages" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("app-id"); got != "app-id-test" {
			t.Errorf("app-id = %q", got)
		}
		if got := r.Header.Get("app-secret"); got != "app-secret-test" {
			t.Errorf("app-secret = %q", got)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("accept = %q", got)
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{
			"BANK_CUP": {
				"name": "CUP",
				"average": 1116.1261,
				"average_buy": 1110.2,
				"average_sell": 1118.3,
				"median": 1115,
				"median_buy": 1110,
				"median_sell": 1118,
				"count": 548,
				"count_buy": 200,
				"count_sell": 348,
				"window_hours": 24,
				"updated_at": "2026-12-12T00:15:31.367Z"
			},
			"BANK_MLC": {
				"name": "MLC",
				"average": 1.2781,
				"median": 1.2928,
				"count": 13,
				"window_hours": 24,
				"updated_at": "2026-12-12T00:15:31.367Z"
			},
			"ZELLE": {
				"name": "Zelle",
				"average": 0,
				"median": 0,
				"count": 0,
				"window_hours": 168,
				"updated_at": "2026-12-12T00:15:31.367Z"
			}
		}`)
	}))
	defer server.Close()

	client := NewClient(server.URL, "app-id-test", "app-secret-test")
	averages, err := client.FetchAverages(context.Background())
	if err != nil {
		t.Fatalf("FetchAverages: %v", err)
	}
	if atomic.LoadInt32(&requests) != 1 {
		t.Fatalf("requests = %d, want 1", requests)
	}
	if len(averages) != 3 {
		t.Fatalf("averages = %d, want 3", len(averages))
	}

	cup := averages["BANK_CUP"]
	if cup.Name != "CUP" || cup.Average != 1116.1261 || cup.Median != 1115 {
		t.Fatalf("BANK_CUP = %+v", cup)
	}
	if cup.Count != 548 || cup.CountBuy != 200 || cup.CountSell != 348 {
		t.Fatalf("BANK_CUP counts = %+v", cup)
	}
	if cup.WindowHours != 24 || cup.UpdatedAtRaw != "2026-12-12T00:15:31.367Z" {
		t.Fatalf("BANK_CUP metadata = %+v", cup)
	}
	if cup.Rate() != 1115 || !cup.HasData() {
		t.Fatalf("BANK_CUP rate = %v, hasData = %v", cup.Rate(), cup.HasData())
	}

	zelle := averages["ZELLE"]
	if zelle.HasData() {
		t.Fatalf("ZELLE should not have data: %+v", zelle)
	}

	mlc := averages["BANK_MLC"]
	if mlc.Rate() != 1.2928 {
		t.Fatalf("BANK_MLC rate = %v", mlc.Rate())
	}
}

func TestFetchAveragesFallsBackToAverage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"BANK_MLC":{"name":"MLC","average":1.5,"median":0,"count":2,"updated_at":"2026-12-12T00:15:31Z"}}`)
	}))
	defer server.Close()

	client := NewClient(server.URL, "", "")
	averages, err := client.FetchAverages(context.Background())
	if err != nil {
		t.Fatalf("FetchAverages: %v", err)
	}
	mlc := averages["BANK_MLC"]
	if mlc.Rate() != 1.5 || !mlc.HasData() {
		t.Fatalf("BANK_MLC = %+v", mlc)
	}
}

func TestFetchAveragesMissingUpdatedAtUsesNow(t *testing.T) {
	now := time.Date(2026, 12, 12, 0, 30, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"BANK_CUP":{"name":"CUP","average":100,"median":100,"count":1}}`)
	}))
	defer server.Close()

	client := NewClient(server.URL, "", "")
	client.now = func() time.Time { return now }

	averages, err := client.FetchAverages(context.Background())
	if err != nil {
		t.Fatalf("FetchAverages: %v", err)
	}
	cup := averages["BANK_CUP"]
	if !cup.UpdatedAt.Equal(now) {
		t.Fatalf("UpdatedAt = %v, want %v", cup.UpdatedAt, now)
	}
	if cup.UpdatedAtRaw != now.Format(time.RFC3339) {
		t.Fatalf("UpdatedAtRaw = %q", cup.UpdatedAtRaw)
	}
}

func TestFetchAveragesEmptyResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{}`)
	}))
	defer server.Close()

	client := NewClient(server.URL, "", "")
	client.attempts = 1
	if _, err := client.FetchAverages(context.Background()); err == nil {
		t.Fatal("expected error")
	}
}

func TestFetchAveragesRetriesServerErrors(t *testing.T) {
	var requests int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer server.Close()

	client := NewClient(server.URL, "", "")
	client.attempts = 2
	client.backoff = 0

	if _, err := client.FetchAverages(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	if atomic.LoadInt32(&requests) != 2 {
		t.Fatalf("requests = %d, want 2", requests)
	}
}

func TestFetchAveragesDoesNotRetryUnauthorized(t *testing.T) {
	var requests int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer server.Close()

	client := NewClient(server.URL, "bad", "bad")
	client.attempts = 3
	client.backoff = 0

	if _, err := client.FetchAverages(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	if atomic.LoadInt32(&requests) != 1 {
		t.Fatalf("requests = %d, want 1", requests)
	}
}
