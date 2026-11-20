// Package config loads Ziz settings from the environment and an optional .env file.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func loadMemoryAndMCP(c *Config) error {
	var err error
	// Long-term memory is separate from the short state.json history and is
	// deliberately opt-in: it contains personal conversation content.
	switch strings.ToLower(get("ZIZ_MEMORY", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Memory = true
	default:
		return errors.New("ZIZ_MEMORY must be on or off")
	}
	if c.MemoryRetentionDays, err = strconv.Atoi(get("ZIZ_MEMORY_RETENTION_DAYS", "365")); err != nil || c.MemoryRetentionDays < 1 {
		return errors.New("ZIZ_MEMORY_RETENTION_DAYS must be a positive integer")
	}
	c.MemoryEmbeddings = strings.ToLower(get("ZIZ_MEMORY_EMBEDDINGS", "ollama"))
	switch c.MemoryEmbeddings {
	case "ollama", "openai":
	default:
		return errors.New("ZIZ_MEMORY_EMBEDDINGS must be ollama or openai")
	}
	c.MemoryOpenAIModel = get("ZIZ_MEMORY_OPENAI_MODEL", "text-embedding-3-small")
	c.MemoryOllamaURL = strings.TrimRight(get("ZIZ_MEMORY_OLLAMA_URL", "http://127.0.0.1:11434"), "/")
	c.MemoryOllamaModel = get("ZIZ_MEMORY_OLLAMA_MODEL", "bge-m3")

	for entry := range strings.SplitSeq(os.Getenv("ZIZ_MCP_SERVERS"), ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		name, url, ok := strings.Cut(entry, "=")
		name, url = strings.TrimSpace(name), strings.TrimSpace(url)
		if !ok || name == "" || url == "" {
			return fmt.Errorf("ZIZ_MCP_SERVERS: bad entry %q, want name=url", entry)
		}
		envName := strings.ToUpper(name)
		tokenValue := os.Getenv("ZIZ_MCP_" + envName + "_TOKEN")
		if strings.EqualFold(name, "search") {
			if apiKey := os.Getenv("ZIZ_MCP_SEARCH_API_KEY"); apiKey != "" {
				tokenValue = apiKey
			}
		}
		if strings.EqualFold(name, "browser") {
			if apiKey := os.Getenv("ZIZ_MCP_BROWSER_API_KEY"); apiKey != "" {
				tokenValue = apiKey
			}
		}
		token, err := resolveSecret(tokenValue)
		if err != nil {
			return fmt.Errorf("ZIZ_MCP_%s_TOKEN: %w", envName, err)
		}
		server := MCPServer{Name: name, URL: url, Token: token}
		if strings.EqualFold(name, "browser") {
			c.BrowserMCP = server
			continue // browser is policy-wrapped, never a generic LLM MCP tool
		}
		c.MCPServers = append(c.MCPServers, server)
	}
	if c.Browserbase {
		if c.BrowserMCP.URL == "" {
			key, keyErr := resolveSecret(os.Getenv("ZIZ_MCP_BROWSER_API_KEY"))
			if keyErr != nil {
				return fmt.Errorf("ZIZ_MCP_BROWSER_API_KEY: %w", keyErr)
			}
			c.BrowserMCP = MCPServer{Name: "browser", URL: "https://mcp.browserbase.com/mcp", Token: key}
		}
		if c.BrowserMCP.Token == "" {
			return errors.New("ZIZ_BROWSERBASE=on requires ZIZ_MCP_BROWSER_API_KEY")
		}
		c.BrowserMCP.Name = "browser"
	}
	return nil
}
