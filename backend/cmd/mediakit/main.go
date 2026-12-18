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
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	"github.com/solarhell/mediakit/backend/gen/mediakit/v1/mediakitv1connect"
	"github.com/solarhell/mediakit/backend/internal/auth"
	"github.com/solarhell/mediakit/backend/internal/gateway"
	"github.com/solarhell/mediakit/backend/internal/node"
	"github.com/solarhell/mediakit/backend/internal/token"
)

type remoteNodeSpec struct {
	Name   string `json:"name"`
	Region string `json:"region"`
	URL    string `json:"url"`
	Token  string `json:"token"`
}

func main() {
	var (
		mode        = flag.String("mode", envOr("MEDIAKIT_MODE", "all"), "run mode: all | gateway | node")
		addr        = flag.String("addr", envOr("MEDIAKIT_ADDR", "127.0.0.1:8080"), "listen address")
		nodeID      = flag.String("node-id", envOr("MEDIAKIT_NODE_ID", "local-node"), "node identifier")
		region      = flag.String("region", envOr("MEDIAKIT_REGION", "default"), "node region tag")
		corsOrigin  = flag.String("cors-origin", envOr("MEDIAKIT_CORS_ORIGIN", "*"), "Access-Control-Allow-Origin")
		nodesConfig = flag.String("nodes-json", os.Getenv("MEDIAKIT_NODES_JSON"), "JSON array of remote nodes for gateway")
	)
	flag.Parse()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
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
			connect.WithInterceptors(auth.NewBearerInterceptor(nodeSecret)),
		)
		mux.Handle(path, handler)
		logger.Info("registered NodeService", "path", path, "node_id", *nodeID, "region", *region)
	}

	if *mode == "all" || *mode == "gateway" {
		var signer *token.Signer
		if secret := os.Getenv("MEDIAKIT_PROXY_SECRET"); secret != "" {
			var err error
			signer, err = token.NewSigner(secret)
			if err != nil {
				logger.Error("invalid MEDIAKIT_PROXY_SECRET", "error", err)
				os.Exit(1)
			}
		}

		remoteNodes := loadRemoteNodes(*nodesConfig, logger)
		gw := gateway.NewService(gateway.Config{
			Nodes:        remoteNodes,
			LocalNode:    localNode,
			ProxyBaseURL: os.Getenv("MEDIAKIT_PROXY_BASE_URL"),
			Signer:       signer,
			Logger:       logger,
		})
		path, handler := mediakitv1connect.NewMediaServiceHandler(gw)
		mux.Handle(path, handler)
		logger.Info("registered MediaService", "path", path, "remote_nodes", len(remoteNodes))
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           h2c.NewHandler(withCORS(mux, *corsOrigin), &http2.Server{}),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("mediakit server listening", "addr", *addr, "mode", *mode)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	logger.Info("mediakit server stopped")
}

func loadRemoteNodes(raw string, logger *slog.Logger) []gateway.RegionalNode {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var specs []remoteNodeSpec
	if err := json.Unmarshal([]byte(raw), &specs); err != nil {
		logger.Error("failed to parse MEDIAKIT_NODES_JSON", "error", err)
		return nil
	}
	httpClient := &http.Client{Timeout: 45 * time.Second}
	nodes := make([]gateway.RegionalNode, 0, len(specs))
	for _, sp := range specs {
		if sp.URL == "" {
			continue
		}
		nodes = append(nodes, gateway.RegionalNode{
			Name:   sp.Name,
			Region: sp.Region,
			Client: mediakitv1connect.NewNodeServiceClient(httpClient, sp.URL),
			Token:  sp.Token,
		})
	}
	return nodes
}

func withCORS(next http.Handler, origin string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Connect-Protocol-Version, Connect-Timeout-Ms, Authorization")
		w.Header().Set("Access-Control-Expose-Headers", "Connect-Protocol-Version")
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
