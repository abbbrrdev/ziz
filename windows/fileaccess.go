//go:build windows

package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// read_file / write_file (задача 46, документы по образцу): a document
// generated from a template and a source file (e.g. an invoice) needs to
// read both off the person's own computer — but only files they named
// themselves, and only from a short allowlist of folders, never anywhere
// else on disk. The matching rules here must stay in lockstep with
// macos/Sources/Ziz/FileAccess.swift's — see
// server/internal/desktop/files.go for the shared vocabulary.

var fileAllowedExtensions = map[string]bool{
	".pdf": true, ".docx": true, ".xlsx": true, ".txt": true,
	".png": true, ".jpg": true, ".jpeg": true,
}

const fileMaxBytes = 20 << 20

var fileSearchDirs = []string{"Desktop", "Documents", "Downloads"}

type fileCandidate struct {
	name string
	path string
	size int64
	tier int
}

// normalizeFileName lowercases, drops the extension, folds punctuation to
// spaces, and folds ё→е — so "Служебка_пример.docx" and "служебка пример"
// compare equal, and so does speech recognition dropping ё («Счет на
// оплату» for «Счёт на оплату», задача 46 доводка round 2 п.4).
func normalizeFileName(name string) string {
	s := name
	if dot := strings.LastIndex(s, "."); dot > 0 {
		s = s[:dot]
	}
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, "ё", "е")
	for _, ch := range []string{"-", "_", ",", "."} {
		s = strings.ReplaceAll(s, ch, " ")
	}
	return strings.Join(strings.Fields(s), " ")
}

// fileMatchTier: 3 = exact match, 2 = one contains the other, 1 = at least
// half the words overlap, 0 = no match.
func fileMatchTier(query, candidateNormalized string) int {
	q := normalizeFileName(query)
	if q == "" {
		return 0
	}
	if q == candidateNormalized {
		return 3
	}
	if strings.Contains(candidateNormalized, q) || strings.Contains(q, candidateNormalized) {
		return 2
	}
	qWords := strings.Fields(q)
	if len(qWords) == 0 {
		return 0
	}
	cWords := map[string]bool{}
	for _, w := range strings.Fields(candidateNormalized) {
		cWords[w] = true
	}
	overlap := 0
	for _, w := range qWords {
		if cWords[w] {
			overlap++
		}
	}
	if overlap*2 >= len(qWords) {
		return 1
	}
	return 0
}

func homeDir() string {
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return "."
}

func searchFiles(query string) []fileCandidate {
	home := homeDir()
	var all []fileCandidate
	for _, dir := range fileSearchDirs {
		entries, err := os.ReadDir(filepath.Join(home, dir))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if !fileAllowedExtensions[ext] {
				continue
			}
			tier := fileMatchTier(query, normalizeFileName(e.Name()))
			if tier == 0 {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			all = append(all, fileCandidate{name: e.Name(), path: filepath.Join(home, dir, e.Name()), size: info.Size(), tier: tier})
		}
	}
	if len(all) == 0 {
		return nil
	}
	best := 0
	for _, c := range all {
		if c.tier > best {
			best = c.tier
		}
	}
	var out []fileCandidate
	for _, c := range all {
		if c.tier == best {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

func mimeTypeForExt(ext string) string {
	switch ext {
	case ".pdf":
		return "application/pdf"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case ".txt":
		return "text/plain"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	default:
		return "application/octet-stream"
	}
}

func runReadFile(query string) Result {
	query = strings.TrimSpace(query)
	if query == "" {
		return Result{Error: "сервер не передал имя файла"}
	}
	matches := searchFiles(query)
	if len(matches) == 0 {
		return Result{Error: fmt.Sprintf("не нашёл файл «%s» на рабочем столе, в документах или загрузках", query)}
	}
	if len(matches) > 1 {
		top := matches
		if len(top) > 3 {
			top = top[:3]
		}
		var cands []FileCandidate
		for _, c := range top {
			cands = append(cands, FileCandidate{Name: c.name, Size: c.size})
		}
		return Result{OK: true, FileCandidates: cands}
	}
	one := matches[0]
	if one.size > fileMaxBytes {
		return Result{Error: fmt.Sprintf("файл «%s» больше 20 МБ", one.name)}
	}
	data, err := os.ReadFile(one.path)
	if err != nil {
		return Result{Error: fmt.Sprintf("не удалось прочитать «%s»: %v", one.name, err)}
	}
	return Result{OK: true, FileName: one.name, FileMime: mimeTypeForExt(strings.ToLower(filepath.Ext(one.name))), FileData: base64.StdEncoding.EncodeToString(data)}
}

func runWriteFile(name, b64 string) Result {
	if name == "" || b64 == "" {
		return Result{Error: "сервер не передал файл для сохранения"}
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return Result{Error: "битые данные файла"}
	}
	// filepath.Base collapses any "../" the server-side name might carry
	// — write_file must never land outside the allowed folders (задача 46
	// доводка п.6), same as the read side's own allowlist.
	safeName := filepath.Base(name)
	dir := filepath.Join(homeDir(), "Desktop")
	dest := uniqueDestination(dir, safeName)
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return Result{Error: fmt.Sprintf("не удалось сохранить файл: %v", err)}
	}
	return Result{OK: true, FileName: filepath.Base(dest)}
}

// uniqueDestination never overwrites an existing file — it tries "name
// (2).ext", "name (3).ext", … until a free path turns up (задача 46
// доводка п.6).
func uniqueDestination(dir, name string) string {
	first := filepath.Join(dir, name)
	if _, err := os.Stat(first); os.IsNotExist(err) {
		return first
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for n := 2; ; n++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, n, ext))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
}
