package app

// testKey is the shared ZIZ_SECRET_KEY stand-in every test in this package
// that opens an encrypted store (store.Open, task.Open, calendar.OpenStore,
// …) passes — задача 54, docs/security-audit-2026-11.md №12.
var testKey = []byte("01234567890123456789012345678901")
