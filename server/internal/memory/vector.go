package memory

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"time"
)

// Entries used to serialise []float32 as JSON numbers. Current files encode a
// signed int8 direction vector as one base64 string. Cosine similarity is
// scale-invariant, so per-vector normalization needs no stored scale factor.
// This cuts bge-m3's 1024-dimensional vectors from roughly 10 KB of JSON to
// 1,366 bytes before encryption/base64 while retaining the search direction.
func (e Entry) MarshalJSON() ([]byte, error) {
	type diskEntry struct {
		ID      string    `json:"id"`
		Text    string    `json:"text"`
		At      time.Time `json:"at"`
		Channel string    `json:"channel"`
		Vector  string    `json:"v,omitempty"`
	}
	return json.Marshal(diskEntry{
		ID: e.ID, Text: e.Text, At: e.At, Channel: e.Channel, Vector: compactVector(e.Vector),
	})
}

func (e *Entry) UnmarshalJSON(b []byte) error {
	var raw struct {
		ID      string          `json:"id"`
		Text    string          `json:"text"`
		At      time.Time       `json:"at"`
		Channel string          `json:"channel"`
		Vector  json.RawMessage `json:"vector"`
		Compact string          `json:"v"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	e.ID, e.Text, e.At, e.Channel = raw.ID, raw.Text, raw.At, raw.Channel
	e.Vector, e.legacyVector = nil, false
	if raw.Compact != "" {
		vector, err := expandVector(raw.Compact)
		if err != nil {
			return err
		}
		e.Vector = vector
		return nil
	}
	if len(raw.Vector) != 0 && string(raw.Vector) != "null" {
		if err := json.Unmarshal(raw.Vector, &e.Vector); err != nil {
			return err
		}
		e.legacyVector = true
	}
	return nil
}

func compactVector(vector []float32) string {
	if len(vector) == 0 {
		return ""
	}
	var largest float32
	for _, value := range vector {
		if absolute := float32(math.Abs(float64(value))); absolute > largest && !math.IsNaN(float64(absolute)) {
			largest = absolute
		}
	}
	if largest == 0 || math.IsInf(float64(largest), 0) {
		return ""
	}
	quantized := make([]byte, len(vector))
	for i, value := range vector {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			continue
		}
		quantized[i] = byte(int8(math.Round(float64(value / largest * 127))))
	}
	return base64.RawStdEncoding.EncodeToString(quantized)
}

func expandVector(compact string) ([]float32, error) {
	quantized, err := base64.RawStdEncoding.DecodeString(compact)
	if err != nil {
		return nil, err
	}
	vector := make([]float32, len(quantized))
	for i, value := range quantized {
		vector[i] = float32(int8(value))
	}
	return vector, nil
}
