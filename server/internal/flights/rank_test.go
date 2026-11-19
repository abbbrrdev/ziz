package flights

import "testing"

func offer(price float64, transfers int) Offer {
	return Offer{Price: price, Transfers: transfers}
}

func TestRankSortsByPrice(t *testing.T) {
	in := []Offer{offer(30000, 1), offer(10000, 1), offer(20000, 1)}
	out := Rank(in, 0, false)
	if len(out) != 3 || out[0].Price != 10000 || out[1].Price != 20000 || out[2].Price != 30000 {
		t.Fatalf("out = %+v", out)
	}
}

// TestRankPromotesCheapDirect is задача 47: "если прямой дороже ≤15% —
// показать его вторым".
func TestRankPromotesCheapDirect(t *testing.T) {
	in := []Offer{offer(10000, 1), offer(11000, 0), offer(12000, 1)}
	out := Rank(in, 0, false)
	if out[0].Price != 10000 || out[1].Price != 11000 || out[1].Transfers != 0 {
		t.Fatalf("out = %+v, want the direct 11000 promoted to position 2", out)
	}
}

func TestRankDoesNotPromoteExpensiveDirect(t *testing.T) {
	in := []Offer{offer(10000, 1), offer(13000, 1), offer(15000, 0)} // 15000 > 10000*1.15
	out := Rank(in, 0, false)
	if out[1].Price != 13000 {
		t.Fatalf("out = %+v, want the expensive direct left in its sorted place", out)
	}
}

func TestRankLeavesOrderWhenCheapestIsAlreadyDirect(t *testing.T) {
	in := []Offer{offer(10000, 0), offer(11000, 1), offer(12000, 0)}
	out := Rank(in, 0, false)
	if out[0].Price != 10000 || out[1].Price != 11000 {
		t.Fatalf("out = %+v", out)
	}
}

func TestRankFiltersByMaxPriceAndDirectOnly(t *testing.T) {
	in := []Offer{offer(10000, 0), offer(15000, 1), offer(25000, 0)}
	out := Rank(in, 20000, false)
	if len(out) != 2 {
		t.Fatalf("maxPrice filter: out = %+v", out)
	}
	out = Rank(in, 0, true)
	if len(out) != 2 {
		t.Fatalf("directOnly filter: out = %+v", out)
	}
	for _, o := range out {
		if o.Transfers != 0 {
			t.Fatalf("directOnly leaked a transfer offer: %+v", o)
		}
	}
}

func TestRankCapsAtMaxResults(t *testing.T) {
	var in []Offer
	for i := 0; i < 10; i++ {
		in = append(in, offer(float64(10000+i*100), 1))
	}
	out := Rank(in, 0, false)
	if len(out) != MaxResults {
		t.Fatalf("len(out) = %d, want %d", len(out), MaxResults)
	}
}

func TestRankEmptyInput(t *testing.T) {
	if out := Rank(nil, 0, false); len(out) != 0 {
		t.Fatalf("out = %+v, want empty", out)
	}
}

// TestCheapestOverallForNoResultsBelowLimit is задача 47: "если ничего не
// нашлось дешевле лимита — показать самый дешёвый вариант".
func TestCheapestOverallForNoResultsBelowLimit(t *testing.T) {
	in := []Offer{offer(30000, 0), offer(25000, 1), offer(40000, 0)}
	filtered := Rank(in, 20000, false)
	if len(filtered) != 0 {
		t.Fatalf("filtered = %+v, want nothing under the limit", filtered)
	}
	best, ok := CheapestOverall(in)
	if !ok || best.Price != 25000 {
		t.Fatalf("best = %+v,%v, want 25000,true", best, ok)
	}
}

func TestCheapestOverallEmpty(t *testing.T) {
	if _, ok := CheapestOverall(nil); ok {
		t.Fatal("want ok=false for an empty slice")
	}
}
