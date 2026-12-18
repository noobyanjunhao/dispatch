// Package httpapi exposes the simulator over REST (Gin) and streams ticks over WebSockets.
package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/noobyanjunhao/dispatch/services/netsim/internal/sim"
)

var (
	wsClients = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "netsim_websocket_clients", Help: "Open WebSocket tick streams.",
	})
	wsDropped = promauto.NewCounter(prometheus.CounterOpts{
		Name: "netsim_websocket_ticks_dropped_total", Help: "Ticks not delivered to a slow WebSocket client.",
	})
)

type ScenarioView struct {
	ID        string     `json:"id"`
	Config    sim.Config `json:"config"`
	State     string     `json:"state"`
	Stats     sim.Stats  `json:"stats"`
	CreatedAt time.Time  `json:"createdAt"`
}

func View(s *sim.Scenario) ScenarioView {
	state, stats := s.Snapshot()
	return ScenarioView{ID: s.ID, Config: s.Config, State: state, Stats: stats, CreatedAt: s.CreatedAt}
}

// New builds the Gin router.
func New(m *sim.Manager, ready func() bool) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery(), requestLog())

	r.GET("/healthz", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	r.GET("/readyz", func(c *gin.Context) {
		if !ready() {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "starting"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ready"})
	})
	r.GET("/metrics", gin.WrapH(promhttp.Handler()))

	v1 := r.Group("/v1")
	v1.POST("/scenarios", func(c *gin.Context) {
		var cfg sim.Config
		if c.Request.ContentLength != 0 {
			if err := c.ShouldBindJSON(&cfg); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
		}
		s, err := m.Create(c.Request.Context(), cfg)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, sim.ErrTooMany) {
				status = http.StatusTooManyRequests
			}
			c.JSON(status, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusCreated, View(s))
	})
	v1.GET("/scenarios", func(c *gin.Context) {
		out := []ScenarioView{}
		for _, s := range m.List() {
			out = append(out, View(s))
		}
		c.JSON(http.StatusOK, out)
	})
	v1.GET("/scenarios/:id", withScenario(m, func(c *gin.Context, s *sim.Scenario) {
		c.JSON(http.StatusOK, View(s))
	}))
	v1.DELETE("/scenarios/:id", func(c *gin.Context) {
		if err := m.Delete(c.Param("id")); err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.Status(http.StatusNoContent)
	})
	v1.GET("/scenarios/:id/links", withScenario(m, func(c *gin.Context, s *sim.Scenario) {
		limit, err := strconv.Atoi(c.DefaultQuery("limit", "100"))
		if err != nil || limit < 1 || limit > 50000 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "limit must be 1..50000"})
			return
		}
		links, total := s.Links(limit, c.Query("kind"))
		c.JSON(http.StatusOK, gin.H{"total": total, "links": links})
	}))
	v1.GET("/scenarios/:id/ws", withScenario(m, streamTicks))
	return r
}

func withScenario(m *sim.Manager, h func(*gin.Context, *sim.Scenario)) gin.HandlerFunc {
	return func(c *gin.Context) {
		s, err := m.Get(c.Param("id"))
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		h(c, s)
	}
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 16 * 1024,
	// Demo service: accept any origin. Put an allow-list here before exposing it publicly.
	CheckOrigin: func(*http.Request) bool { return true },
}

const (
	writeWait  = 5 * time.Second
	pongWait   = 30 * time.Second
	pingPeriod = pongWait * 9 / 10
)

// streamTicks pushes every tick to the client as JSON until either side goes away.
func streamTicks(c *gin.Context, s *sim.Scenario) {
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return // Upgrade already wrote the HTTP error
	}
	defer conn.Close()
	wsClients.Inc()
	defer wsClients.Dec()

	ticks, unsubscribe := s.Subscribe(16)
	defer unsubscribe()

	// Reader: handles pongs and notices when the client disconnects.
	closed := make(chan struct{})
	conn.SetReadLimit(4096)
	_ = conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(pongWait)) })
	go func() {
		defer close(closed)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	ping := time.NewTicker(pingPeriod)
	defer ping.Stop()
	var lastTick int64
	for {
		select {
		case <-closed:
			return
		case t, ok := <-ticks:
			if !ok { // scenario deleted
				_ = conn.WriteControl(websocket.CloseMessage,
					websocket.FormatCloseMessage(websocket.CloseNormalClosure, "scenario stopped"), time.Now().Add(writeWait))
				return
			}
			if lastTick != 0 && t.Stats.Tick > lastTick+1 {
				wsDropped.Add(float64(t.Stats.Tick - lastTick - 1))
			}
			lastTick = t.Stats.Tick
			_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := conn.WriteJSON(t); err != nil {
				return
			}
		case <-ping.C:
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeWait)); err != nil {
				return
			}
		}
	}
}

func requestLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		if c.Request.URL.Path == "/healthz" || c.Request.URL.Path == "/readyz" || c.Request.URL.Path == "/metrics" {
			return
		}
		slog.Info("http", "method", c.Request.Method, "path", c.FullPath(), "status", c.Writer.Status(),
			"ms", time.Since(start).Milliseconds())
	}
}
