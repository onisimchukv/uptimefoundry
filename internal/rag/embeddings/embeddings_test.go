// SPDX-License-Identifier: Apache-2.0

package embeddings

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMockProvider_NormalizationAndDimension(t *testing.T) {
	provider := NewMockProvider(768)
	if provider.Dimension() != 768 {
		t.Fatalf("expected dim 768, got %d", provider.Dimension())
	}

	ctx := context.Background()
	vec, err := provider.Embed(ctx, "High HTTP 504 gateway timeout on Payment Service")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(vec) != 768 {
		t.Fatalf("expected 768 elements, got %d", len(vec))
	}

	// Verify unit normalization: sqrt(sum(v_i^2)) ≈ 1.0
	var sumSq float64
	for _, v := range vec {
		sumSq += float64(v * v)
	}
	norm := math.Sqrt(sumSq)
	if math.Abs(norm-1.0) > 1e-4 {
		t.Fatalf("expected unit norm (1.0), got %f", norm)
	}

	// Determinism check: same string yields identical vector
	vec2, _ := provider.Embed(ctx, "High HTTP 504 gateway timeout on Payment Service")
	for i := range vec {
		if vec[i] != vec2[i] {
			t.Fatalf("expected deterministic output, element %d differed: %f vs %f", i, vec[i], vec2[i])
		}
	}
}

func TestMockProvider_Batch(t *testing.T) {
	provider := NewMockProvider(768)
	texts := []string{"Doc 1", "Doc 2", "Doc 3"}
	batch, err := provider.EmbedBatch(context.Background(), texts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(batch) != 3 {
		t.Fatalf("expected 3 embeddings, got %d", len(batch))
	}
}

func TestHTTPProvider_Decodes1DAnd2DResponses(t *testing.T) {
	t.Run("2D", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[[0.1,0.2,0.3]]`))
		}))
		defer ts.Close()

		vec, err := NewHTTPProvider(ts.URL, 3).Embed(context.Background(), "hello")
		if err != nil {
			t.Fatalf("expected 2D TEI response to decode, got error: %v", err)
		}
		if len(vec) != 3 || math.Abs(float64(vec[1]-0.2)) > 1e-6 {
			t.Fatalf("unexpected decoded vector: %v", vec)
		}
	})

	t.Run("1D", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[0.4,0.5,0.6]`))
		}))
		defer ts.Close()

		vec, err := NewHTTPProvider(ts.URL, 3).Embed(context.Background(), "hello")
		if err != nil {
			t.Fatalf("expected 1D response to decode, got error: %v", err)
		}
		if len(vec) != 3 || math.Abs(float64(vec[2]-0.6)) > 1e-6 {
			t.Fatalf("unexpected decoded vector: %v", vec)
		}
	})
}
