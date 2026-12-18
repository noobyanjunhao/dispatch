// Command netsimctl is a small client for netsim.
//
//	netsimctl create   [-http localhost:8080] [-config '{"satellites":2000}']
//	netsimctl ws       [-http localhost:8080] -id ID [-n 5] [-clients 1]
//	netsimctl grpc     [-grpc localhost:9090] -id ID [-n 5]
//	netsimctl delete   [-http localhost:8080] -id ID
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	pb "github.com/noobyanjunhao/dispatch/services/netsim/gen/netsim/v1"
	"github.com/noobyanjunhao/dispatch/services/netsim/internal/sim"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	cmd, args := os.Args[1], os.Args[2:]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	httpAddr := fs.String("http", "localhost:8080", "netsim HTTP address")
	grpcAddr := fs.String("grpc", "localhost:9090", "netsim gRPC address")
	id := fs.String("id", "", "scenario id")
	n := fs.Int("n", 5, "ticks to receive before exiting")
	clients := fs.Int("clients", 1, "concurrent WebSocket clients")
	cfgJSON := fs.String("config", "{}", "scenario config as JSON")
	_ = fs.Parse(args)

	var err error
	switch cmd {
	case "create":
		err = create(*httpAddr, *cfgJSON)
	case "ws":
		err = watchWS(*httpAddr, *id, *n, *clients)
	case "grpc":
		err = watchGRPC(*grpcAddr, *id, *n)
	case "delete":
		err = del(*httpAddr, *id)
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: netsimctl create|ws|grpc|delete [flags]")
	os.Exit(2)
}

func create(addr, cfgJSON string) error {
	resp, err := http.Post("http://"+addr+"/v1/scenarios", "application/json", bytes.NewBufferString(cfgJSON))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, body)
	}
	var v struct{ ID string }
	_ = json.Unmarshal(body, &v)
	fmt.Println(v.ID)
	return nil
}

func del(addr, id string) error {
	req, _ := http.NewRequest(http.MethodDelete, "http://"+addr+"/v1/scenarios/"+id, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

// watchWS opens `clients` WebSocket streams; the first one prints its ticks.
func watchWS(addr, id string, n, clients int) error {
	url := "ws://" + addr + "/v1/scenarios/" + id + "/ws"
	var (
		wg       sync.WaitGroup
		received atomic.Int64
		failed   atomic.Int64
	)
	start := time.Now()
	for c := 0; c < clients; c++ {
		wg.Add(1)
		go func(c int) {
			defer wg.Done()
			conn, _, err := websocket.DefaultDialer.Dial(url, nil)
			if err != nil {
				failed.Add(1)
				if c == 0 {
					fmt.Fprintln(os.Stderr, "dial:", err)
				}
				return
			}
			defer conn.Close()
			for i := 0; i < n; i++ {
				var t sim.Tick
				if err := conn.ReadJSON(&t); err != nil {
					failed.Add(1)
					return
				}
				received.Add(1)
				if c == 0 {
					printStats(t.Stats.Tick, t.Stats.ActiveLinks, t.Stats.ISLLinks, t.Stats.GroundLinks,
						t.Stats.LinksUp, t.Stats.LinksDown, t.Stats.PacketsDelivered, t.Stats.PacketsDropped,
						t.Stats.MeanLatencyMs, t.Stats.TickComputeMs)
				}
			}
		}(c)
	}
	wg.Wait()
	fmt.Printf("websocket clients=%d ticks received=%d failed clients=%d elapsed=%s\n",
		clients, received.Load(), failed.Load(), time.Since(start).Round(time.Millisecond))
	if failed.Load() > 0 {
		return fmt.Errorf("%d clients failed", failed.Load())
	}
	return nil
}

func watchGRPC(addr, id string, n int) error {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer conn.Close()
	client := pb.NewSimulatorClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(n+30)*time.Second)
	defer cancel()

	sc, err := client.GetScenario(ctx, &pb.GetScenarioRequest{Id: id})
	if err != nil {
		return err
	}
	fmt.Printf("grpc: scenario %s state=%s satellites=%d groundStations=%d\n",
		sc.GetId(), sc.GetState(), sc.GetConfig().GetSatellites(), sc.GetConfig().GetGroundStations())
	stream, err := client.StreamTicks(ctx, &pb.StreamTicksRequest{Id: id})
	if err != nil {
		return err
	}
	for i := 0; i < n; i++ {
		t, err := stream.Recv()
		if err != nil {
			return err
		}
		s := t.GetStats()
		printStats(s.GetTick(), int(s.GetActiveLinks()), int(s.GetIslLinks()), int(s.GetGroundLinks()),
			int(s.GetLinksUp()), int(s.GetLinksDown()), s.GetPacketsDelivered(), s.GetPacketsDropped(),
			s.GetMeanLatencyMs(), s.GetTickComputeMs())
	}
	links, err := client.ListLinks(ctx, &pb.ListLinksRequest{Id: id, Limit: 3})
	if err != nil {
		return err
	}
	fmt.Printf("grpc: %d links in total; longest:\n", links.GetTotal())
	for _, l := range links.GetLinks() {
		fmt.Printf("  %s <-> %s %-6s %7.1f km %6.2f ms loss=%.4f\n", l.GetA(), l.GetB(), l.GetKind(),
			l.GetDistanceKm(), l.GetLatencyMs(), l.GetLossRate())
	}
	return nil
}

func printStats(tick int64, links, isl, ground, up, down int, delivered, dropped int64, lat, compute float64) {
	fmt.Printf("tick=%-4d links=%-6d isl=%-5d ground=%-5d up=%-4d down=%-4d delivered=%-7d dropped=%-5d meanLatency=%.2fms compute=%.1fms\n",
		tick, links, isl, ground, up, down, delivered, dropped, lat, compute)
}
