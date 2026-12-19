package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	"github.com/solarhell/mediakit/backend/gen/mediakit/v1/mediakitv1connect"
	"github.com/solarhell/mediakit/backend/internal/auth"
	"github.com/solarhell/mediakit/backend/internal/controller"
	"github.com/solarhell/mediakit/backend/internal/gateway"
	"github.com/solarhell/mediakit/backend/internal/hotupgrade"
	"github.com/solarhell/mediakit/backend/internal/node"
	"github.com/solarhell/mediakit/backend/internal/ratelimit"
	"github.com/solarhell/mediakit/backend/internal/store"
	"github.com/solarhell/mediakit/backend/internal/token"
	"github.com/solarhell/mediakit/backend/internal/traceid"
)

// Overridden at build time via -ldflags "-X main.version=vX.Y.Z".
var version = "dev"

type remoteNodeSpec struct {
	Name   string `json:"name"`
	Region string `json:"region"`
	URL    string `json:"url"`
	Token  string `json:"token"`
}

func main() {
	var (
		mode            = flag.String("mode", envOr("MEDIAKIT_MODE", "all"), "run mode: all | gateway | node")
		addr            = flag.String("addr", envOr("MEDIAKIT_ADDR", "127.0.0.1:8080"), "main listen address")
		managementAddr  = flag.String("management-addr", envOr("MEDIAKIT_MANAGEMENT_ADDR", ""), "optional loopback management/status listen address")
		upgradeSocket   = flag.String("upgrade-socket", envOr("MEDIAKIT_UPGRADE_SOCKET", ""), "optional unix socket path for zero-downtime SCM_RIGHTS dual-slot handover")
		dbPath          = flag.String("db-path", envOr("MEDIAKIT_DB_PATH", ""), "optional SQLite path for permanent metadata & stats")
		nodeID          = flag.String("node-id", envOr("MEDIAKIT_NODE_ID", "local-node"), "node identifier")
		region          = flag.String("region", envOr("MEDIAKIT_REGION", "default"), "node region tag")
		slot            = flag.String("slot", envOr("MEDIAKIT_SLOT", ""), "optional systemd dual-slot identifier (a | b)")
		corsOrigin      = flag.String("cors-origin", envOr("MEDIAKIT_CORS_ORIGIN", "*"), "Access-Control-Allow-Origin")
		nodesConfig     = flag.String("nodes-json", os.Getenv("MEDIAKIT_NODES_JSON"), "JSON array of remote nodes for gateway")
		reconcilePeriod = flag.Duration("reconcile-interval", 60*time.Second, "node health reconciliation interval")
	)
	flag.Parse()

	startedAt := time.Now().UTC()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	startupMode := hotupgrade.ModeCold
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":           true,
			"version":      version,
			"pid":          os.Getpid(),
			"slot":         *slot,
			"startup_mode": string(startupMode),
		})
	})

	var localNode *node.Service
	if *mode == "all" || *mode == "node" {
		localNode = node.NewService(node.Config{
			NodeID:             *nodeID,
			Region:             *region,
			YtdlpBin:           envOr("MEDIAKIT_YTDLP_BIN", "yt-dlp"),
			YtdlpProxy:         os.Getenv("MEDIAKIT_YTDLP_PROXY"),
			CFAccountID:        os.Getenv("MEDIAKIT_CF_ACCOUNT_ID"),
			CFAPIToken:         os.Getenv("MEDIAKIT_CF_API_TOKEN"),
			SelfHostedKitesurf: os.Getenv("MEDIAKIT_SELF_HOSTED_KITESURF_URL"),
			Logger:             logger,
		})

		nodeSecret := os.Getenv("MEDIAKIT_NODE_TOKEN")
		nodeServer := connect.NewServer(
			traceid.NewServerInterceptor(logger, *nodeID, *region),
			auth.NewBearerInterceptor(nodeSecret),
		)
		mediakitv1connect.RegisterNodeServiceHandler(nodeServer, localNode)
		connecthttp.Mount(mux, nodeServer)
		logger.Info("registered NodeService", "service", mediakitv1connect.NodeServiceName, "node_id", *nodeID, "region", *region)
	}

	var reconciler *controller.Reconciler
	var gw *gateway.Service
	var dbStore *store.Store
	reconcileCtx, cancelReconcile := context.WithCancel(context.Background())
	defer cancelReconcile()

	if *mode == "all" || *mode == "gateway" {
		if *dbPath != "" {
			var err error
			dbStore, err = store.Open(*dbPath, logger)
			if err != nil {
				logger.Error("failed to open sqlite store", "path", *dbPath, "error", err)
				os.Exit(1)
			}
			logger.Info("opened sqlite metadata store", "path", *dbPath)
		}

		var signer *token.Signer
		if secret := os.Getenv("MEDIAKIT_PROXY_SECRET"); secret != "" {
			var err error
			signer, err = token.NewSigner(secret)
			if err != nil {
				logger.Error("invalid MEDIAKIT_PROXY_SECRET", "error", err)
				os.Exit(1)
			}
		}

		remoteNodes, targets := loadRemoteNodes(*nodesConfig, logger)
		if len(targets) > 0 {
			reconciler = controller.NewReconciler(targets, *reconcilePeriod, logger)
			go reconciler.Run(reconcileCtx)
		}

		powSecret := envOr("MEDIAKIT_POW_SECRET", os.Getenv("MEDIAKIT_PROXY_SECRET"))
		guard := ratelimit.NewGuard(ratelimit.Config{
			APIKeys:           ratelimit.ParseCSV(os.Getenv("MEDIAKIT_API_KEYS")),
			AllowedOrigins:    ratelimit.ParseCSV(os.Getenv("MEDIAKIT_ALLOWED_ORIGINS")),
			GeneralPerMin:     envInt("MEDIAKIT_GENERAL_PER_MIN", 60),
			MissPerMin:        envInt("MEDIAKIT_MISS_PER_MIN", 10),
			MissPerHour:       envInt("MEDIAKIT_MISS_PER_HOUR", 80),
			MaxInflightPerIP:  envInt("MEDIAKIT_MAX_INFLIGHT_PER_IP", 2),
			MaxGlobalUpstream: envInt("MEDIAKIT_MAX_GLOBAL_UPSTREAM", 8),
			PowSecret:         powSecret,
			PowThreshold10Min: envInt("MEDIAKIT_POW_THRESHOLD_10M", 5),
			Logger:            logger,
		})

		gw = gateway.NewService(gateway.Config{
			Nodes:         remoteNodes,
			LocalNode:     localNode,
			LocalNodeID:   *nodeID,
			LocalRegion:   *region,
			LocalKitesurf: localNode.HasKitesurf(),
			HealthChecker: reconciler,
			Store:         dbStore,
			Guard:         guard,
			ProxyBaseURL:  os.Getenv("MEDIAKIT_PROXY_BASE_URL"),
			Signer:        signer,
			Logger:        logger,
		})
		mediaServer := connect.NewServer(
			traceid.NewServerInterceptor(logger, *nodeID, *region),
			guard.NewServerInterceptor(mediakitv1connect.MediaServiceParseProcedure),
		)
		mediakitv1connect.RegisterMediaServiceHandler(mediaServer, gw)
		connecthttp.Mount(mux, mediaServer)
		logger.Info("registered MediaService",
			"service", mediakitv1connect.MediaServiceName,
			"remote_nodes", len(remoteNodes),
			"pow_enabled", powSecret != "",
			"origin_guard", os.Getenv("MEDIAKIT_ALLOWED_ORIGINS") != "",
		)
	}

	specs := []hotupgrade.ListenerSpec{{Name: "api", Addr: *addr}}
	if *managementAddr != "" {
		specs = append(specs, hotupgrade.ListenerSpec{Name: "mgmt", Addr: *managementAddr})
	}

	acquired, err := hotupgrade.Acquire(context.Background(), *upgradeSocket, specs, version)
	if err != nil {
		logger.Error("failed to acquire listeners", "upgrade_socket", *upgradeSocket, "error", err)
		os.Exit(1)
	}
	startupMode = acquired.Mode

	srv := &http.Server{
		Handler:           h2c.NewHandler(ratelimit.WithClientIP(withCORS(mux, *corsOrigin)), &http2.Server{}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	apiErr := startServingHTTP(srv, acquired.Listeners["api"])

	var mgmtSrv *http.Server
	var mgmtErr <-chan error
	if *managementAddr != "" {
		mgmtMux := buildManagementMux(startedAt, *mode, *slot, startupMode, reconciler, gw, dbStore)
		mgmtSrv = &http.Server{
			Handler:           mgmtMux,
			ReadHeaderTimeout: 10 * time.Second,
		}
		mgmtErr = startServingHTTP(mgmtSrv, acquired.Listeners["mgmt"])
		logger.Info("mediakit management server listening", "addr", *managementAddr, "slot", *slot)
	}

	upgradeSrv, err := acquired.Complete()
	if err != nil {
		acquired.Abort()
		logger.Error("failed to complete hotupgrade handover", "error", err)
		os.Exit(1)
	}
	defer func() { _ = upgradeSrv.Close() }()

	upgradeCtx, cancelUpgrade := context.WithCancel(context.Background())
	defer cancelUpgrade()
	go upgradeSrv.Serve(upgradeCtx)

	logger.Info("mediakit server listening",
		"addr", *addr,
		"mode", *mode,
		"version", version,
		"slot", *slot,
		"startup_mode", string(startupMode),
		"upgrade_socket", *upgradeSocket,
		"pid", os.Getpid(),
	)

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	select {
	case sig := <-sigCh:
		logger.Info("received shutdown signal, draining", "signal", sig.String(), "slot", *slot, "pid", os.Getpid())
	case <-upgradeSrv.Draining():
		logger.Info("successor slot took over listeners, draining and exiting", "slot", *slot, "pid", os.Getpid())
	case err := <-apiErr:
		if err != nil {
			logger.Error("api server error", "error", err)
		}
	case err := <-mgmtErr:
		if err != nil {
			logger.Error("management server error", "error", err)
		}
	}

	cancelUpgrade()
	cancelReconcile()
	_ = upgradeSrv.Close()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	if mgmtSrv != nil {
		_ = mgmtSrv.Shutdown(shutdownCtx)
	}
	if dbStore != nil {
		_ = dbStore.Close()
	}
	logger.Info("mediakit server drained and stopped", "slot", *slot, "pid", os.Getpid())
}

func startServingHTTP(srv *http.Server, ln net.Listener) <-chan error {
	errCh := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()
	return errCh
}

func buildManagementMux(
	startedAt time.Time,
	mode string,
	slot string,
	startupMode hotupgrade.Mode,
	reconciler *controller.Reconciler,
	gw *gateway.Service,
	dbStore *store.Store,
) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		var statsSummary store.Summary
		if dbStore != nil {
			statsSummary, _ = dbStore.Summary(r.Context())
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"version":        version,
			"pid":            os.Getpid(),
			"mode":           mode,
			"slot":           slot,
			"startup_mode":   string(startupMode),
			"started_at":     startedAt,
			"uptime_seconds": int64(time.Since(startedAt).Seconds()),
			"nodes":          reconciler.Snapshot(),
			"cache":          gw.CacheStats(),
			"ratelimit":      gw.GuardStats(),
			"stats":          statsSummary,
		})
	})
	mux.HandleFunc("/reconcile", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if reconciler != nil {
			reconciler.ProbeAll(r.Context())
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":    true,
			"nodes": reconciler.Snapshot(),
		})
	})
	return mux
}

func loadRemoteNodes(raw string, logger *slog.Logger) ([]gateway.RegionalNode, []controller.Target) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var specs []remoteNodeSpec
	if err := json.Unmarshal([]byte(raw), &specs); err != nil {
		logger.Error("failed to parse MEDIAKIT_NODES_JSON", "error", err)
		return nil, nil
	}
	httpClient := &http.Client{Timeout: 45 * time.Second}
	nodes := make([]gateway.RegionalNode, 0, len(specs))
	targets := make([]controller.Target, 0, len(specs))
	for _, sp := range specs {
		if sp.URL == "" {
			continue
		}
		client := mediakitv1connect.NewNodeServiceClient(
			connect.NewClient(
				connecthttp.NewTransport(httpClient, sp.URL),
				traceid.NewClientInterceptor(),
			),
		)
		nodes = append(nodes, gateway.RegionalNode{
			Name:   sp.Name,
			Region: sp.Region,
			Client: client,
			Token:  sp.Token,
		})
		targets = append(targets, controller.Target{
			Name:   sp.Name,
			Region: sp.Region,
			URL:    sp.URL,
			Client: client,
			Token:  sp.Token,
		})
	}
	return nodes, targets
}

func withCORS(next http.Handler, rawOrigin string) http.Handler {
	allowed := ratelimit.ParseCSV(rawOrigin)
	allowAll := len(allowed) == 0 || (len(allowed) == 1 && allowed[0] == "*")
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, o := range allowed {
		allowedSet[strings.TrimRight(strings.ToLower(o), "/")] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if allowAll {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		} else {
			reqOrigin := strings.TrimSpace(r.Header.Get("Origin"))
			if _, ok := allowedSet[strings.TrimRight(strings.ToLower(reqOrigin), "/")]; ok {
				w.Header().Set("Access-Control-Allow-Origin", reqOrigin)
				w.Header().Add("Vary", "Origin")
			}
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Connect-Protocol-Version, Connect-Timeout-Ms, Authorization, X-Request-ID, traceparent, X-API-Key, X-Mediakit-Pow")
		w.Header().Set("Access-Control-Expose-Headers", "Connect-Protocol-Version, X-Request-ID, X-Trace-ID, X-Mediakit-Cache, Retry-After, RateLimit-Limit, RateLimit-Remaining, RateLimit-Reset, X-Mediakit-Pow-Challenge")
		w.Header().Set("Access-Control-Max-Age", "600")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return n
	}
	return fallback
}
