package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestRatesV2RequiresAuth(t *testing.T) {
	env := setupEnv(t, 60, 10)

	response := env.request(http.MethodGet, "/v2/rates", nil, nil, nil)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", response.Code)
	}
}

func TestRatesV2Aggregate(t *testing.T) {
	env := setupEnv(t, 60, 10)

	response := env.request(http.MethodGet, "/v2/rates", nil, env.headers(), nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}

	var payload ratesV2Response
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if payload.Mode != "aggregate" || !payload.Fixed || payload.SampleSize != 25 {
		t.Fatalf("payload = %+v", payload)
	}
	if len(payload.Filter) != 2 || payload.Filter[0] != "eltoque" || payload.Filter[1] != "qvapay" {
		t.Fatalf("filter = %v", payload.Filter)
	}

	eltoque := payload.Data["eltoque"]
	if eltoque.Rates["USD"].Rate != 20 || eltoque.Rates["USD"].RecordsUsed != 3 {
		t.Fatalf("eltoque USD = %+v", eltoque.Rates["USD"])
	}
	if eltoque.LastCollectedAt == "" {
		t.Fatal("eltoque last_collected_at is empty")
	}

	qvapay := payload.Data["qvapay"]
	cup := qvapay.Rates["BANK_CUP"]
	if cup.Rate != 1115 || cup.RecordsUsed != 1 {
		t.Fatalf("qvapay BANK_CUP = %+v", cup)
	}
	if len(cup.Metadata) == 0 {
		t.Fatal("qvapay metadata missing")
	}
}

func TestRatesV2FixedFalse(t *testing.T) {
	env := setupEnv(t, 60, 10)

	response := env.request(http.MethodGet, "/v2/rates?fixed=false", nil, env.headers(), nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}

	var payload ratesV2Response
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if payload.Data["eltoque"].Rates["USD"].Rate != 30 {
		t.Fatalf("USD = %+v", payload.Data["eltoque"].Rates["USD"])
	}
}

func TestRatesV2Filter(t *testing.T) {
	env := setupEnv(t, 60, 10)

	cases := []struct {
		target      string
		status      int
		platforms   int
		currency    string
		expectValue float64
	}{
		{"/v2/rates?filter=qvapay", http.StatusOK, 1, "BANK_CUP", 1115},
		{"/v2/rates?filter=eltoque,qvapay&currency=USD", http.StatusOK, 1, "USD", 20},
		{"/v2/rates?filter=all&currency=BANK_CUP", http.StatusOK, 1, "BANK_CUP", 1115},
		{"/v2/rates?filter=unknown", http.StatusBadRequest, 0, "", 0},
	}

	for _, test := range cases {
		response := env.request(http.MethodGet, test.target, nil, env.headers(), nil)
		if response.Code != test.status {
			t.Fatalf("%s status = %d, want %d, body = %s", test.target, response.Code, test.status, response.Body.String())
		}
		if test.status != http.StatusOK {
			continue
		}

		var payload ratesV2Response
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("%s decode: %v", test.target, err)
		}
		if len(payload.Data) != test.platforms {
			t.Fatalf("%s platforms = %d, want %d", test.target, len(payload.Data), test.platforms)
		}
		for _, platform := range payload.Data {
			if _, ok := platform.Rates[test.currency]; !ok {
				t.Fatalf("%s missing %s", test.target, test.currency)
			}
			if platform.Rates[test.currency].Rate != test.expectValue {
				t.Fatalf("%s rate = %v, want %v", test.target, platform.Rates[test.currency].Rate, test.expectValue)
			}
		}
	}
}

func TestRatesV2Series(t *testing.T) {
	env := setupEnv(t, 60, 10)

	response := env.request(
		http.MethodGet,
		"/v2/rates?date_from=2026-11-08&date_to=2026-11-08&filter=eltoque&currency=USD&limit=2",
		nil,
		env.headers(),
		nil,
	)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}

	var payload seriesV2Response
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if payload.Mode != "series" || payload.Limit != 2 || payload.DateFrom != "2026-11-08" || payload.DateTo != "2026-11-08" {
		t.Fatalf("payload = %+v", payload)
	}
	usd := payload.Data["eltoque"].Rates["USD"]
	if len(usd.Points) != 2 || !usd.Truncated {
		t.Fatalf("USD series = %+v", usd)
	}
	if usd.Points[0].Rate != 30 || usd.Points[1].Rate != 20 {
		t.Fatalf("points = %+v", usd.Points)
	}
}

func TestRatesV2SeriesNoData(t *testing.T) {
	env := setupEnv(t, 60, 10)

	response := env.request(
		http.MethodGet,
		"/v2/rates?date_from=2026-11-09&filter=eltoque",
		nil,
		env.headers(),
		nil,
	)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}

	response = env.request(
		http.MethodGet,
		"/v2/rates?date_from=2026-11-09&filter=eltoque&currency=USD",
		nil,
		env.headers(),
		nil,
	)
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
}

func TestRatesV2Validation(t *testing.T) {
	env := setupEnv(t, 60, 10)

	cases := []struct {
		target string
		status int
	}{
		{"/v2/rates?fixed=maybe", http.StatusBadRequest},
		{"/v2/rates?date_from=not-a-date", http.StatusBadRequest},
		{"/v2/rates?date_from=2026-11-09&date_to=2026-11-08", http.StatusBadRequest},
		{"/v2/rates?date_from=2026-11-08&limit=0", http.StatusBadRequest},
		{"/v2/rates?date_from=2026-11-08&limit=10001", http.StatusBadRequest},
		{"/v2/rates?currency=XXX", http.StatusNotFound},
	}

	for _, test := range cases {
		response := env.request(http.MethodGet, test.target, nil, env.headers(), nil)
		if response.Code != test.status {
			t.Fatalf("%s status = %d, want %d, body = %s", test.target, response.Code, test.status, response.Body.String())
		}
	}
}

func TestPlatformsV2(t *testing.T) {
	env := setupEnv(t, 60, 10)

	response := env.request(http.MethodGet, "/v2/platforms", nil, env.headers(), nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}

	var payload platformsV2Response
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(payload.Data) != 2 {
		t.Fatalf("platforms = %+v", payload.Data)
	}

	found := false
	for _, info := range payload.Data {
		if info.Platform != "qvapay" {
			continue
		}
		found = true
		if !info.Available || len(info.Currencies) != 1 || info.Currencies[0] != "BANK_CUP" {
			t.Fatalf("qvapay = %+v", info)
		}
	}
	if !found {
		t.Fatal("qvapay platform missing")
	}
}
