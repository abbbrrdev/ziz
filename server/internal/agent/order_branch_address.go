package agent

import (
	"context"
	"time"

	"github.com/rauan/ziz/internal/chainsite"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/orderflow"
	"github.com/rauan/ziz/internal/places"
)

// branchAddressSources fill addresses the OSM directory lacks, in order of
// cost: the chain's own site (free, robots.txt, cached 7 days), then 2GIS —
// a metered demo key, only for branches still without any address. The
// directory's own addresses come first: deploy/update-places.sh geocodes
// every place offline (internal/osm.EnrichFile).
type branchAddressSources struct {
	sites  *chainsite.Client
	twogis places.Finder // nil without ZIZ_2GIS_KEY
}

// SetBranchAddressSources wires the chain-site reader and the metered 2GIS
// client (either may be nil).
func (a *Agent) SetBranchAddressSources(sites *chainsite.Client, twogis places.Finder) {
	a.branchAddr = branchAddressSources{sites: sites, twogis: twogis}
}

// needsAddress: no address, or only a street without a house number.
func needsAddress(b orderflow.Branch) bool {
	return b.Address == "" || !chainsite.HasHouse(b.Address)
}

func (a *Agent) fillBranchAddresses(ctx context.Context, city kino.City, business string, names []string, branches []orderflow.Branch, sites []string) []orderflow.Branch {
	src := a.branchAddr
	if src.sites != nil && anyBranch(branches, needsAddress) {
		for _, site := range sites {
			if !chainsite.Allowed(site) {
				continue
			}
			sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			entries := src.sites.Addresses(sctx, site)
			cancel()
			for i, b := range branches {
				if !needsAddress(b) {
					continue
				}
				if e, ok := chainsite.Match(entries, b.Phone, b.Address); ok {
					branches[i].Address = chainsite.Tidy(e.Address)
					if b.Phone == "" && len(e.Phones) > 0 {
						branches[i].Phone = e.Phones[0]
					}
				}
			}
			break // one official site is enough
		}
	}
	noAddress := func(b orderflow.Branch) bool { return b.Address == "" && b.Landmark == "" }
	if src.twogis == nil || !anyBranch(branches, noAddress) {
		return branches
	}
	found, err := src.twogis.Search(ctx, business, city.Lat, city.Lon, 30_000, 10, a.now().In(a.loc))
	if err != nil {
		a.log.Info("2GIS address fallback skipped", "err", err) // limit reached or no key: go on without it
		return branches
	}
	for i, b := range branches {
		if !noAddress(b) {
			continue
		}
		for _, p := range found {
			if p.Address == "" || !orderflow.SameChain(p.Name, names...) {
				continue
			}
			samePhone := b.Phone != "" && (places.Phone(p.WhatsApp) == b.Phone || containsPhone(p.Phones, b.Phone))
			close := (b.Lat != 0 || b.Lon != 0) && p.Lat != 0 && places.DistKm(b.Lat, b.Lon, p.Lat, p.Lon) <= 0.15
			if samePhone || close {
				branches[i].Address = p.Address
				break
			}
		}
	}
	return branches
}

func anyBranch(bs []orderflow.Branch, f func(orderflow.Branch) bool) bool {
	for _, b := range bs {
		if f(b) {
			return true
		}
	}
	return false
}

func containsPhone(phones []string, want string) bool {
	for _, p := range phones {
		if places.Phone(p) == want {
			return true
		}
	}
	return false
}
