// Command ziz-places adds addresses to the OpenStreetMap places extract
// offline (deploy/update-places.sh runs it once a week): a place without
// addr:street gets the nearest building's street and number, or the
// nearest street, plus the mall/business centre and district around it.
//
//	ziz-places geocode -places places.geojsonseq -context context.geojsonseq -out enriched.geojsonseq
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/rauan/ziz/internal/osm"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "geocode" {
		fmt.Fprintln(os.Stderr, "usage: ziz-places geocode -places IN -context CTX -out OUT")
		os.Exit(2)
	}
	fs := flag.NewFlagSet("geocode", flag.ExitOnError)
	in := fs.String("places", "", "places extract (geojsonseq)")
	ctx := fs.String("context", "", "context extract: buildings, streets, malls, districts (geojsonseq)")
	out := fs.String("out", "", "where to write the enriched extract")
	_ = fs.Parse(os.Args[2:])
	if *in == "" || *ctx == "" || *out == "" {
		fs.Usage()
		os.Exit(2)
	}
	st, err := osm.EnrichFile(*in, *ctx, *out)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ziz-places:", err)
		os.Exit(1)
	}
	fmt.Println(st)
}
