package watch

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// UserAgent is sent on every request a Source makes, honestly naming the
// bot and how to reach whoever runs it — the task's own requirement
// ("честный User-Agent «ZizBot (+контакт)»").
const UserAgent = "ZizBot/1.0 (+https://ziz.kz/bot; following robots.txt)"

// Blocked lists hosts checked for this task where automated access is not
// available, with the concrete reason CheckAccess should give a person
// instead of silently failing (or, worse, scraping anyway). Checked
// case-insensitively, keyed by the bare host.
//
// Researched 2026-11-14 — re-check before trusting an old "blocked" verdict
// if a site's policy may have changed since.
var Blocked = map[string]string{
	"krisha.kz": "пользовательское соглашение Kolesa Group прямо запрещает автоматический доступ и " +
		"извлечение данных без письменного разрешения (п. 5.3–5.4) — есть и у www.kolesa.kz, оно общее для обоих сайтов",
	"www.krisha.kz": "пользовательское соглашение Kolesa Group прямо запрещает автоматический доступ и " +
		"извлечение данных без письменного разрешения (п. 5.3–5.4) — есть и у www.kolesa.kz, оно общее для обоих сайтов",
	"kolesa.kz":     "то же соглашение Kolesa Group, что и у krisha.kz — автоматический доступ без письменного разрешения запрещён",
	"www.kolesa.kz": "то же соглашение Kolesa Group, что и у krisha.kz — автоматический доступ без письменного разрешения запрещён",
	"kaspi.kz": "robots.txt закрывает страницы поиска/каталога и явно блокирует известных сборщиков данных (MJ12bot, Gigabot, " +
		"dotbot) — официального API цен для сторонних нет",
	"olx.kz":          "сайт отвечает 403 от анти-бот защиты (CloudFront) даже на обычный запрос, включая запрос robots.txt",
	"www.olx.kz":      "сайт отвечает 403 от анти-бот защиты (CloudFront) даже на обычный запрос, включая запрос robots.txt",
	"ticketon.kz":     "каждый запрос уходит в очередь антибот-системы (Queue-it) ещё до какой-либо страницы — обходить такую защиту нельзя",
	"www.ticketon.kz": "каждый запрос уходит в очередь антибот-системы (Queue-it) ещё до какой-либо страницы — обходить такую защиту нельзя",
}

// CheckAccess decides whether rawURL may be polled: known-blocked hosts
// (see Blocked) are refused outright with the researched reason; anything
// else is checked against that host's own robots.txt for UserAgent (and
// "*"). ok is false whenever a person should be told the truth rather than
// have Ziz try anyway.
func CheckAccess(ctx context.Context, client *http.Client, rawURL string) (ok bool, reason string, err error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false, "", err
	}
	if why, blocked := Blocked[strings.ToLower(u.Hostname())]; blocked {
		return false, why, nil
	}
	allowed, err := robotsAllow(ctx, client, u)
	if err != nil {
		// A robots.txt that doesn't exist or doesn't load is the normal,
		// permissive case for the vast majority of sites — don't punish a
		// legitimate feed for a transient fetch error.
		return true, "", nil
	}
	if !allowed {
		return false, "robots.txt этого сайта запрещает автоматический доступ к этой странице", nil
	}
	return true, "", nil
}

// robotsAllow fetches u's host-level robots.txt and applies the longest-
// matching-prefix rule (the de-facto standard) across every group that
// names "*" or mentions our own user-agent.
func robotsAllow(ctx context.Context, client *http.Client, u *url.URL) (bool, error) {
	robotsURL := fmt.Sprintf("%s://%s/robots.txt", u.Scheme, u.Host)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, robotsURL, nil)
	if err != nil {
		return true, err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return true, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return true, nil // no robots.txt — nothing restricts us
	}
	rules := parseRobots(resp.Body)
	return rules.allowed(u.Path), nil
}

type robotsRule struct {
	prefix string
	allow  bool
}

type robotsRules struct{ rules []robotsRule }

// allowed applies the longest-matching-prefix rule: among every rule whose
// prefix matches path, the longest one wins; no match at all means allow.
func (r robotsRules) allowed(path string) bool {
	best := -1
	allow := true
	for _, rule := range r.rules {
		if rule.prefix == "" || !strings.HasPrefix(path, rule.prefix) {
			continue
		}
		if len(rule.prefix) > best {
			best, allow = len(rule.prefix), rule.allow
		}
	}
	return allow
}

// parseRobots collects Disallow/Allow lines from every group that applies
// to "*" or to our own user-agent (matched case-insensitively as a
// substring, same leniency real crawlers use for their own name).
func parseRobots(body io.Reader) robotsRules {
	sc := bufio.NewScanner(body)
	var rules robotsRules
	relevant := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if line == "" {
			continue
		}
		field, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		field, value = strings.ToLower(strings.TrimSpace(field)), strings.TrimSpace(value)
		switch field {
		case "user-agent":
			relevant = value == "*" || strings.Contains(strings.ToLower(UserAgent), strings.ToLower(value)) || strings.Contains(strings.ToLower(value), "zizbot")
		case "disallow":
			if relevant && value != "" {
				rules.rules = append(rules.rules, robotsRule{prefix: value, allow: false})
			}
		case "allow":
			if relevant {
				rules.rules = append(rules.rules, robotsRule{prefix: value, allow: true})
			}
		}
	}
	return rules
}
