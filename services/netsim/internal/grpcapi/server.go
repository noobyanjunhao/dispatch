// Package grpcapi implements the netsim.v1.Simulator gRPC service.
package grpcapi

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	pb "github.com/noobyanjunhao/dispatch/services/netsim/gen/netsim/v1"
	"github.com/noobyanjunhao/dispatch/services/netsim/internal/sim"
)

type Server struct {
	pb.UnimplementedSimulatorServer
	m *sim.Manager
}

func New(m *sim.Manager) *Server { return &Server{m: m} }

func (s *Server) CreateScenario(ctx context.Context, req *pb.CreateScenarioRequest) (*pb.Scenario, error) {
	sc, err := s.m.Create(ctx, configFromPB(req.GetConfig()))
	if err != nil {
		if errors.Is(err, sim.ErrTooMany) {
			return nil, status.Error(codes.ResourceExhausted, err.Error())
		}
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	return scenarioToPB(sc), nil
}

func (s *Server) GetScenario(_ context.Context, req *pb.GetScenarioRequest) (*pb.Scenario, error) {
	sc, err := s.get(req.GetId())
	if err != nil {
		return nil, err
	}
	return scenarioToPB(sc), nil
}

func (s *Server) ListScenarios(context.Context, *pb.ListScenariosRequest) (*pb.ListScenariosResponse, error) {
	resp := &pb.ListScenariosResponse{}
	for _, sc := range s.m.List() {
		resp.Scenarios = append(resp.Scenarios, scenarioToPB(sc))
	}
	return resp, nil
}

func (s *Server) DeleteScenario(_ context.Context, req *pb.DeleteScenarioRequest) (*pb.DeleteScenarioResponse, error) {
	if err := s.m.Delete(req.GetId()); err != nil {
		return nil, status.Error(codes.NotFound, err.Error())
	}
	return &pb.DeleteScenarioResponse{}, nil
}

func (s *Server) ListLinks(_ context.Context, req *pb.ListLinksRequest) (*pb.ListLinksResponse, error) {
	sc, err := s.get(req.GetId())
	if err != nil {
		return nil, err
	}
	limit := int(req.GetLimit())
	if limit <= 0 {
		limit = 100
	}
	links, total := sc.Links(min(limit, 50000), req.GetKind())
	resp := &pb.ListLinksResponse{Total: int32(total)}
	for _, l := range links {
		resp.Links = append(resp.Links, &pb.Link{
			A: l.A, B: l.B, Kind: l.Kind, DistanceKm: l.DistanceKm, LatencyMs: l.LatencyMs,
			CapacityMbps: l.CapacityMbps, LossRate: l.LossRate, Delivered: l.Delivered, Dropped: l.Dropped,
		})
	}
	return resp, nil
}

func (s *Server) StreamTicks(req *pb.StreamTicksRequest, stream pb.Simulator_StreamTicksServer) error {
	sc, err := s.get(req.GetId())
	if err != nil {
		return err
	}
	ticks, unsubscribe := sc.Subscribe(16)
	defer unsubscribe()
	for {
		select {
		case <-stream.Context().Done():
			return nil
		case t, ok := <-ticks:
			if !ok {
				return nil // scenario stopped
			}
			msg := &pb.Tick{ScenarioId: t.ScenarioID, Stats: statsToPB(t.Stats), EventsTruncated: int32(t.EventsTruncated)}
			for _, e := range t.Events {
				msg.Events = append(msg.Events, &pb.LinkEvent{A: e.A, B: e.B, Up: e.Up})
			}
			if err := stream.Send(msg); err != nil {
				return err
			}
		}
	}
}

func (s *Server) get(id string) (*sim.Scenario, error) {
	sc, err := s.m.Get(id)
	if err != nil {
		return nil, status.Error(codes.NotFound, err.Error())
	}
	return sc, nil
}

func configFromPB(c *pb.ScenarioConfig) sim.Config {
	if c == nil {
		return sim.Config{}
	}
	return sim.Config{
		Source: c.GetSource(), Satellites: int(c.GetSatellites()), Planes: int(c.GetPlanes()),
		AltitudeKm: c.GetAltitudeKm(), InclinationDeg: c.GetInclinationDeg(),
		GroundStations: int(c.GetGroundStations()), MaxISLRangeKm: c.GetMaxIslRangeKm(),
		MaxISLPerSatellite: int(c.GetMaxIslPerSatellite()), MaxLinksPerGroundStation: int(c.GetMaxLinksPerGroundStation()),
		MinElevationDeg: c.GetMinElevationDeg(), TickMs: int(c.GetTickMs()), TimeScale: c.GetTimeScale(),
		PacketsPerLink: int(c.GetPacketsPerLink()), Seed: c.GetSeed(),
	}
}

func scenarioToPB(sc *sim.Scenario) *pb.Scenario {
	state, stats := sc.Snapshot()
	c := sc.Config
	return &pb.Scenario{
		Id: sc.ID, State: state, Stats: statsToPB(stats), CreatedAt: timestamppb.New(sc.CreatedAt),
		Config: &pb.ScenarioConfig{
			Source: c.Source, Satellites: int32(c.Satellites), Planes: int32(c.Planes),
			AltitudeKm: c.AltitudeKm, InclinationDeg: c.InclinationDeg, GroundStations: int32(c.GroundStations),
			MaxIslRangeKm: c.MaxISLRangeKm, MaxIslPerSatellite: int32(c.MaxISLPerSatellite),
			MaxLinksPerGroundStation: int32(c.MaxLinksPerGroundStation), MinElevationDeg: c.MinElevationDeg,
			TickMs: int32(c.TickMs), TimeScale: c.TimeScale, PacketsPerLink: int32(c.PacketsPerLink), Seed: c.Seed,
		},
	}
}

func statsToPB(s sim.Stats) *pb.Stats {
	return &pb.Stats{
		Tick: s.Tick, SimTimeS: s.SimTimeS, Nodes: int32(s.Nodes), ActiveLinks: int32(s.ActiveLinks),
		IslLinks: int32(s.ISLLinks), GroundLinks: int32(s.GroundLinks), LinksUp: int32(s.LinksUp),
		LinksDown: int32(s.LinksDown), PacketsSent: s.PacketsSent, PacketsDelivered: s.PacketsDelivered,
		PacketsDropped: s.PacketsDropped, MeanLatencyMs: s.MeanLatencyMs, TickComputeMs: s.TickComputeMs,
	}
}
