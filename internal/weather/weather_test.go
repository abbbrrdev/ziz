package weather

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestForecastAndAirQuality(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/forecast":
			w.Write([]byte(`{"latitude":51.142353,"longitude":71.41831,"daily_units":{"temperature_2m_max":"°C"},"daily":{"time":["2026-11-05"],"temperature_2m_max":[6.9],"temperature_2m_min":[-2.3],"precipitation_sum":[0.00],"windspeed_10m_max":[15.6]}}`))
		case "/air-quality":
			w.Write([]byte(`{"latitude":51.199997,"longitude":71.40001,"current":{"time":"2026-11-05T11:00","interval":3600,"pm2_5":7.3,"european_aqi":25}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), ForecastURL: srv.URL + "/forecast", AirQualityURL: srv.URL + "/air-quality"}

	fc, err := c.Forecast(context.Background(), 51.18, 71.44)
	if err != nil {
		t.Fatal(err)
	}
	if fc.TempMaxC != 6.9 || fc.TempMinC != -2.3 || fc.PrecipMM != 0 || fc.WindMaxKMH != 15.6 {
		t.Fatalf("%+v", fc)
	}

	aq, err := c.AirQuality(context.Background(), 51.18, 71.44)
	if err != nil {
		t.Fatal(err)
	}
	if aq.PM25 != 7.3 || aq.EuropeanAQI != 25 {
		t.Fatalf("%+v", aq)
	}
}

func TestForecastHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), ForecastURL: srv.URL, AirQualityURL: srv.URL}
	if _, err := c.Forecast(context.Background(), 0, 0); err == nil {
		t.Fatal("expected error")
	}
	if _, err := c.AirQuality(context.Background(), 0, 0); err == nil {
		t.Fatal("expected error")
	}
}
