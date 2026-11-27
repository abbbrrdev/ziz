package scheduler

// testKey is the shared ZIZ_SECRET_KEY stand-in for store.Open in this
// package's tests — задача 54, docs/security-audit-2026-11.md №12.
var testKey = []byte("01234567890123456789012345678901")
