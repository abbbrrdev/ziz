package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/app"
	"github.com/rauan/ziz/internal/config"
)

func localClassifierAvailable(cfg *config.Config, client *http.Client) bool {
	if cfg.LocalURL == "" || cfg.LocalModel == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(cfg.LocalURL, "/")+"/models", nil)
	if err != nil {
		return false
	}
	if cfg.LocalKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.LocalKey)
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}

func runClassifierEval(cfg *config.Config) error {
	if cfg.LocalURL == "" || cfg.LocalModel == "" {
		return fmt.Errorf("local classifier is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(cfg.LocalURL, "/")+"/models", nil)
	if err != nil {
		return err
	}
	if cfg.LocalKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.LocalKey)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("local classifier unavailable")
	}
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("local classifier unavailable (HTTP %d)", resp.StatusCode)
	}
	cases := []struct {
		text               string
		continuation, want bool
	}{
		{"Данияр, смешная история!", false, false}, {"Аня, согласен с тобой", false, false}, {"Я уже дома", false, false},
		{"А если бюджет 10 тысяч?", true, true}, {"А есть дешевле?", true, true}, {"Какой вариант лучше?", true, true},
		{"Кто знает хорошую кондитерскую?", false, true}, {"Помогите найти торт", false, true}, {"Надо забронировать столик", false, true}, {"Скинул", true, true},
	}
	failures := 0
	for i, c := range cases {
		got := app.EvalGroupClassifier(context.Background(), cfg, c.text, c.continuation)
		if got != c.want {
			failures++
			fmt.Printf("classifier example %d FAIL: got %v want %v\n", i+1, got, c.want)
		} else {
			fmt.Printf("classifier example %d PASS\n", i+1)
		}
	}
	if failures > 0 {
		return fmt.Errorf("classifier: %d/%d failed", failures, len(cases))
	}
	fmt.Printf("classifier: %d/%d passed\n", len(cases), len(cases))
	return nil
}
