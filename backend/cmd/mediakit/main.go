package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"github.com/cloudflare/tableflip"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	"github.com/solarhell/mediakit/backend/gen/mediakit/v1/mediakitv1connect"
	"github.com/solarhell/mediakit/backend/internal/auth"
	"github.com/solarhell/mediakit/backend/internal/controller"
	"github.com/solarhell/mediakit/backend/internal/gateway"
	"github.com/solarhell/mediakit/backend/internal/node"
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
		pidFile         = flag.String("pid-file", envOr("MEDIAKIT_PID_FILE", ""), "optional PID file for tableflip zero-downtime upgrades")
		dbPath          = flag.String("db-path", envOr("MEDIAKIT_DB_PATH", ""), "optional SQLite path for permanent metadata & stats")
		nodeID          = flag.String("node-id", envOr("MEDIAKIT_NODE_ID", "local-node"), "node identifier")
		region          = flag.String("region", envOr("MEDIAKIT_REGION", "default"), "node region tag")
		corsOrigin      = flag.String("cors-origin", envOr("MEDIAKIT_CORS_ORIGIN", "*"), "Access-Control-Allow-Origin")
		nodesConfig     = flag.String("nodes-json", os.Getenv("MEDIAKIT_NODES_JSON"), "JSON array of remote nodes for gateway")
		reconcilePeriod = flag.Duration("reconcile-interval", 60*time.Second, "node health reconciliation interval")
	)
	flag.Parse()

	startedAt := time.Now().UTC()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	upg, err := tableflip.New(tableflip.Options{PIDFile: *pidFile})
	if err != nil {
		logger.Error("failed to initialize tableflip upgrader", "error", err)
		os.Exit(1)
	}
	defer upg.Stop()

	// Handle SIGHUP for zero-downtime binary reload and SIGINT/SIGTERM for graceful shutdown.
	go func() {
		sigCh := make(chan os.Signal, 2)
		signal.Notify(sigCh, syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
		for sig := range sigCh {
			switch sig {
			case syscall.SIGHUP:
				logger.Info("received SIGHUP, starting tableflip zero-downtime upgrade", "pid", os.Getpid(), "version", version)
				if err := upg.Upgrade(); err != nil {
					logger.Error("tableflip upgrade failed", "error", err)
				}
			case syscall.SIGINT, syscall.SIGTERM:
				logger.Info("received shutdown signal", "signal", sig.String(), "pid", os.Getpid())
				upg.Stop()
				return
			}
		}
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      true,
			"version": version,
			"pid":     os.Getpid(),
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
		path, handler := mediakitv1connect.NewNodeServiceHandler(
			localNode,
			connect.WithInterceptors(
				traceid.NewServerInterceptor(logger, *nodeID, *region),
				auth.NewBearerInterceptor(nodeSecret),
			),
		)
		mux.Handle(path, handler)
		logger.Info("registered NodeService", "path", path, "node_id", *nodeID, "region", *region)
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

		gw = gateway.NewService(gateway.Config{
			Nodes:         remoteNodes,
			LocalNode:     localNode,
			LocalNodeID:   *nodeID,
			LocalRegion:   *region,
			LocalKitesurf: localNode.HasKitesurf(),
			HealthChecker: reconciler,
			Store:         dbStore,
			ProxyBaseURL:  os.Getenv("MEDIAKIT_PROXY_BASE_URL"),
			Signer:        signer,
			Logger:        logger,
		})
		path, handler := mediakitv1connect.NewMediaServiceHandler(
			gw,
			connect.WithInterceptors(traceid.NewServerInterceptor(logger, *nodeID, *region)),
		)
		mux.Handle(path, handler)
		logger.Info("registered MediaService", "path", path, "remote_nodes", len(remoteNodes))
	}

	ln, err := upg.Listen("tcp", *addr)
	if err != nil {
		logger.Error("failed to listen on main address", "addr", *addr, "error", err)
		os.Exit(1)
	}

	srv := &http.Server{
		Handler:           h2c.NewHandler(withCORS(mux, *corsOrigin), &http2.Server{}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		logger.Info("mediakit server listening", "addr", *addr, "mode", *mode, "version", version, "pid", os.Getpid())
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server error", "error", err)
			upg.Stop()
		}
	}()

	var mgmtSrv *http.Server
	if *managementAddr != "" {
		mgmtLn, err := upg.Listen("tcp", *managementAddr)
		if err != nil {
			logger.Error("failed to listen on management address", "addr", *managementAddr, "error", err)
			os.Exit(1)
		}
		mgmtMux := buildManagementMux(startedAt, *mode, reconciler, gw, dbStore)
		mgmtSrv = &http.Server{
			Handler:           mgmtMux,
			ReadHeaderTimeout: 10 * time.Second,
		}
		go func() {
			logger.Info("mediakit management server listening", "addr", *managementAddr)
			if err := mgmtSrv.Serve(mgmtLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logger.Error("management server error", "error", err)
			}
		}()
	}

	if err := upg.Ready(); err != nil {
		logger.Error("tableflip ready failed", "error", err)
		os.Exit(1)
	}

	<-upg.Exit()
	// Stop background reconciliation immediately so the old process never duplicates work
	// while draining in-flight HTTP requests during a tableflip handoff.
	cancelReconcile()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	if mgmtSrv != nil {
		_ = mgmtSrv.Shutdown(shutdownCtx)
	}
	if dbStore != nil {
		_ = dbStore.Close()
	}
	logger.Info("mediakit server drained and stopped", "pid", os.Getpid())
}

func buildManagementMux(startedAt time.Time, mode string, reconciler *controller.Reconciler, gw *gateway.Service, dbStore *store.Store) *http.ServeMux {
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
			"started_at":     startedAt,
			"uptime_seconds": int64(time.Since(startedAt).Seconds()),
			"nodes":          reconciler.Snapshot(),
			"cache":          gw.CacheStats(),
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
			httpClient,
			sp.URL,
			connect.WithInterceptors(traceid.NewClientInterceptor()),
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

func withCORS(next http.Handler, origin string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Connect-Protocol-Version, Connect-Timeout-Ms, Authorization, X-Request-ID, traceparent")
		w.Header().Set("Access-Control-Expose-Headers", "Connect-Protocol-Version, X-Request-ID, X-Trace-ID")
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
