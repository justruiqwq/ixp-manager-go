// Command snmpsim is a tiny SNMPv2c switch simulator for exercising IXP
// Manager's poller without a real switch:
//
//	go run ./tools/snmpsim -listen 127.0.0.1:161 -community public -platform cisco-xe -ports 48
//
// Point a switch's hostname at the listener (e.g. 127.0.0.1) with the same
// SNMP community and run `ixpm switch:snmp-poll <switch>`.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"ixpm/internal/services/snmp"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:161", "UDP address to serve on")
	community := flag.String("community", "public", "SNMPv2c community")
	platform := flag.String("platform", "cisco-xe", "cisco-xe | cisco-ios | cisco-nxos | junos | arista | extreme | linux")
	ports := flag.Int("ports", 48, "number of interfaces")
	flag.Parse()
	sim, err := snmp.NewSimulator(*listen, *community, snmp.DemoTable(*platform, *ports))
	if err != nil {
		fmt.Fprintln(os.Stderr, "snmpsim:", err)
		os.Exit(1)
	}
	defer sim.Close()
	fmt.Printf("snmpsim: serving a %s with %d ports on %s (community %s)\n", *platform, *ports, sim.Addr(), *community)
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	<-ch
}
