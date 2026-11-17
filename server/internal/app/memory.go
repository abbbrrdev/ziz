package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/memory"
	"github.com/rauan/ziz/internal/usage"
)

func openMemory(cfg *config.Config, meters ...*usage.Recorder) (*memory.Store, error) {
	var meter *usage.Recorder
	if len(meters) > 0 {
		meter = meters[0]
	}
	var embedder memory.Embedder
	switch cfg.MemoryEmbeddings {
	case "ollama":
		embedder = memory.NewOllamaEmbedder(cfg.MemoryOllamaURL, cfg.MemoryOllamaModel)
	case "openai":
		embedder = memory.NewOpenAIEmbedder(cfg.OpenAIKey, cfg.MemoryOpenAIModel, meter)
	default:
		return nil, fmt.Errorf("unknown memory embeddings %q", cfg.MemoryEmbeddings)
	}
	return memory.Open(cfg.DataDir, cfg.SecretKey, cfg.MemoryRetentionDays, embedder)
}

// memoryBench measures the currently selected embedder against synthetic
// Russian text in a temporary encrypted store. It never reads or mutates a
// person's data; run it once for each ZIZ_MEMORY_EMBEDDINGS setting.
func memoryBench(ctx context.Context) error {
	cfg, err := config.Load(".env")
	if err != nil {
		return err
	}
	if !cfg.Memory {
		return fmt.Errorf("memory-bench needs ZIZ_MEMORY=on")
	}
	dir, err := os.MkdirTemp("", "ziz-memory-bench-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	benchCfg := *cfg
	benchCfg.DataDir = dir
	s, err := openMemory(&benchCfg)
	if err != nil {
		return err
	}
	now := time.Now()
	text := strings.Repeat("Обсуждали подарок маме: билеты в театр и ужин после спектакля. ", 11)
	start := time.Now()
	var records []memory.Record
	for i := 0; i < 10; i++ {
		records = append(records, memory.Record{Role: "user", Text: text, At: now.Add(time.Duration(i) * time.Minute)})
	}
	if err := s.Index(ctx, "bench", "benchmark", records...); err != nil {
		return err
	}
	indexed := time.Since(start)
	start = time.Now()
	results, err := s.Search(ctx, "bench", "какой подарок маме я хотел?", time.Time{}, 5)
	if err != nil {
		return err
	}
	searched := time.Since(start)
	diskBytes := s.DiskBytes()
	fmt.Printf("memory benchmark (%s/%s): index 10 chunks: %s; search: %s; encrypted disk: %d bytes (%d bytes/chunk); matches: %d\n",
		cfg.MemoryEmbeddings, memoryModel(cfg), indexed.Round(time.Millisecond), searched.Round(time.Millisecond), diskBytes, diskBytes/10, len(results))
	return nil
}

// startMemoryBackfill retries chunks whose first background index ran while
// Ollama was unavailable. It owns its goroutine so serve.go stays wiring-only.
func (a *app) startMemoryBackfill(ctx context.Context, wg *sync.WaitGroup) {
	if !a.cfg.Memory {
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.agent.BackfillMemory(ctx)
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.agent.BackfillMemory(ctx)
			}
		}
	}()
}

func memoryModel(cfg *config.Config) string {
	if cfg.MemoryEmbeddings == "openai" {
		return cfg.MemoryOpenAIModel
	}
	return cfg.MemoryOllamaModel
}
