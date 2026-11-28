// rendercmp renders a router configuration from the test database using the
// Go generator so it can be diffed against the PHP output.
package main

import (
	"context"
	"fmt"
	"os"
	"strconv"

	"ixpm/internal/config"
	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/services/routercfg"
	"ixpm/internal/store"
)

func main() {
	handle := os.Args[1]
	d, err := db.Open(config.DBConfig{Host: "127.0.0.1", Port: 3306, Database: "ixp", Username: "ixp", Password: "password"})
	if err != nil {
		panic(err)
	}
	cfg := &config.Config{}
	cfg.IXP.IRRDB.DefaultMaxPrefixes = 250
	cfg.IXP.IRRDB.DefaultMaxPrefixesV6 = 50
	st := store.New(d)
	g := routercfg.New(cfg, st, routercfg.IrrdbSource{
		ASNs: func(ctx context.Context, custID int64, protocol int) ([]string, error) {
			a, err := st.Irrdb.ASNsForCustomer(ctx, custID, protocol)
			out := make([]string, len(a))
			for i, x := range a {
				out[i] = strconv.FormatInt(x, 10)
			}
			return out, err
		},
		Prefixes: func(ctx context.Context, custID int64, protocol int) ([]string, error) {
			return st.Irrdb.ForCustomerAndProtocol(ctx, custID, protocol, "prefix")
		},
	}, func(ctx context.Context, custID int64, vlanID *int64, protocol *int64) ([]models.RouteServerFilterProd, error) {
		f, err := st.Routing.RSFiltersForRouter(ctx, custID, *vlanID, *protocol)
		out := make([]models.RouteServerFilterProd, len(f))
		for i := range f {
			out[i] = models.RouteServerFilterProd{RouteServerFilter: f[i]}
		}
		return out, err
	})
	g.Env = "testing"
	rt, err := st.Routing.RouterByHandle(context.Background(), handle)
	if err != nil {
		panic(err)
	}
	out, err := g.Render(context.Background(), rt)
	if err != nil {
		panic(err)
	}
	fmt.Print(out)
}
