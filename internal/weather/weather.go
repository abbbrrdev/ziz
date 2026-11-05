// Package weather reads today's forecast and air quality from Open-Meteo
// (no API key needed) by coordinates.
package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type Client struct {
	HTTP          *http.Client
	ForecastURL   string
	AirQualityURL string
}

func New() *Client {
	return &Client{
		HTTP:          &http.Client{Timeout: 10 * time.Second},
		ForecastURL:   "https://api.open-meteo.com/v1/forecast",
		AirQualityURL: "https://air-quality-api.open-meteo.com/v1/air-quality",
	}
}

type Forecast struct {
	TempMinC   float64
	TempMaxC   float64
	PrecipMM   float64
	WindMaxKMH float64
}

type AirQuality struct {
	PM25        float64
	EuropeanAQI int
}

// Forecast returns today's min/max temperature, precipitation and max wind
// at the given coordinates.
func (c *Client) Forecast(ctx context.Context, lat, lon float64) (Forecast, error) {
	u := fmt.Sprintf("%s?latitude=%g&longitude=%g&daily=temperature_2m_max,temperature_2m_min,precipitation_sum,windspeed_10m_max&timezone=auto&forecast_days=1",
		c.ForecastURL, lat, lon)
	var raw struct {
		Daily struct {
			TempMax []float64 `json:"temperature_2m_max"`
			TempMin []float64 `json:"temperature_2m_min"`
			Precip  []float64 `json:"precipitation_sum"`
			Wind    []float64 `json:"windspeed_10m_max"`
		} `json:"daily"`
	}
	if err := c.get(ctx, u, &raw); err != nil {
		return Forecast{}, err
	}
	if len(raw.Daily.TempMax) == 0 {
		return Forecast{}, fmt.Errorf("open-meteo: no forecast data")
	}
	return Forecast{
		TempMaxC:   raw.Daily.TempMax[0],
		TempMinC:   raw.Daily.TempMin[0],
		PrecipMM:   raw.Daily.Precip[0],
		WindMaxKMH: raw.Daily.Wind[0],
	}, nil
}

// AirQuality returns the current PM2.5 and European Air Quality Index.
func (c *Client) AirQuality(ctx context.Context, lat, lon float64) (AirQuality, error) {
	u := fmt.Sprintf("%s?latitude=%g&longitude=%g&current=pm2_5,european_aqi&timezone=auto",
		c.AirQualityURL, lat, lon)
	var raw struct {
		Current struct {
			PM25 float64 `json:"pm2_5"`
			AQI  float64 `json:"european_aqi"`
		} `json:"current"`
	}
	if err := c.get(ctx, u, &raw); err != nil {
		return AirQuality{}, err
	}
	return AirQuality{PM25: raw.Current.PM25, EuropeanAQI: int(raw.Current.AQI)}, nil
}

func (c *Client) get(ctx context.Context, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("open-meteo: HTTP %d: %s", resp.StatusCode, truncate(string(body), 200))
	}
	return json.Unmarshal(body, out)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
