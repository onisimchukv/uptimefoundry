// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/onisimchukv/uptimefoundry/internal/adapters"
	dockeradapter "github.com/onisimchukv/uptimefoundry/internal/adapters/docker"
	"github.com/onisimchukv/uptimefoundry/internal/adapters/host"
	k8sadapter "github.com/onisimchukv/uptimefoundry/internal/adapters/kubernetes"
	"github.com/onisimchukv/uptimefoundry/internal/agent/actuator"
	"github.com/onisimchukv/uptimefoundry/internal/agent/protocol"
	"github.com/onisimchukv/uptimefoundry/internal/auth"
	"github.com/onisimchukv/uptimefoundry/internal/config"
	cpagent "github.com/onisimchukv/uptimefoundry/internal/controlplane/agent"
	cphttp "github.com/onisimchukv/uptimefoundry/internal/controlplane/http"
	"github.com/onisimchukv/uptimefoundry/internal/controlplane/ws"
	"github.com/onisimchukv/uptimefoundry/internal/core/models"
	"github.com/onisimchukv/uptimefoundry/internal/core/ports"
	"github.com/onisimchukv/uptimefoundry/internal/core/topology"
	"github.com/onisimchukv/uptimefoundry/internal/graph"
	"github.com/onisimchukv/uptimefoundry/internal/graph/age"
	"github.com/onisimchukv/uptimefoundry/internal/graph/fallback"
	"github.com/onisimchukv/uptimefoundry/internal/graph/traverser"
	"github.com/onisimchukv/uptimefoundry/internal/investigation/ai"
	"github.com/onisimchukv/uptimefoundry/internal/investigation/correlator"
	mcpserver "github.com/onisimchukv/uptimefoundry/internal/mcp/server"
	"github.com/onisimchukv/uptimefoundry/internal/rag/embeddings"
	"github.com/onisimchukv/uptimefoundry/internal/rag/graphrag"
	"github.com/onisimchukv/uptimefoundry/internal/rag/indexer"
	"github.com/onisimchukv/uptimefoundry/internal/storage/postgres"
	"github.com/onisimchukv/uptimefoundry/internal/telemetry"
	"github.com/onisimchukv/uptimefoundry/internal/telemetry/providers/loki"
	"github.com/onisimchukv/uptimefoundry/internal/telemetry/providers/victoriametrics"
)

var (
	version   = "v0.2.0-dev"
	buildTime = time.Now().UTC().Format(time.RFC3339)

	// Repositories shared across main() and its handlers. Other repositories
	// are declared as locals inside main() to avoid package-level shadowing.
	agentRepo        *postgres.AgentRepository
	relationshipRepo *postgres.RelationshipRepository
	userRepo         ports.UserRepository
	wsServer         *ws.Server
)

// Helper function to convert backend Agent/Relationship models to frontend Node/Edge format
func convertToTopologyResponse(topology *topology.TopologyResponse) map[string]interface{} {
	// Convert agents to nodes
	nodes := make([]map[string]interface{}, 0, len(topology.Nodes))
	for _, agent := range topology.Nodes {
		// Calculate uptime from StartedAt
		uptimeSeconds := int64(time.Since(agent.StartedAt).Seconds())

		node := map[string]interface{}{
			"id":       agent.AgentID,
			"type":     agent.AgentType,
			"label":    agent.HostFingerprint,
			"status":   agent.HealthStatus,
			"metadata": make(map[string]interface{}),
		}
		// Add agent-specific fields to metadata
		node["metadata"].(map[string]interface{})["hostname"] = agent.HostFingerprint
		node["metadata"].(map[string]interface{})["environment_id"] = agent.EnvironmentID
		node["metadata"].(map[string]interface{})["agent_type"] = agent.AgentType
		node["metadata"].(map[string]interface{})["tier"] = agent.Tier
		node["metadata"].(map[string]interface{})["health_status"] = agent.HealthStatus
		node["metadata"].(map[string]interface{})["uptime_seconds"] = uptimeSeconds
		if !agent.LastHeartbeatAt.IsZero() {
			node["metadata"].(map[string]interface{})["last_heartbeat"] = agent.LastHeartbeatAt.Format(time.RFC3339)
		}
		nodes = append(nodes, node)
	}

	// Convert relationships to edges
	edges := make([]map[string]interface{}, 0, len(topology.Edges))
	for _, rel := range topology.Edges {
		edge := map[string]interface{}{
			"source":   rel.SourceAgentID,
			"target":   rel.TargetAgentID,
			"type":     rel.Type,
			"metadata": make(map[string]interface{}),
		}
		// Add relationship-specific fields to metadata
		edge["metadata"].(map[string]interface{})["description"] = rel.Attributes
		if !rel.CreatedAt.IsZero() {
			edge["metadata"].(map[string]interface{})["created_at"] = rel.CreatedAt.Format(time.RFC3339)
		}
		edges = append(edges, edge)
	}

	// Build response
	response := map[string]interface{}{
		"nodes": nodes,
		"edges": edges,
		"metadata": map[string]interface{}{
			"cluster_id":   topology.Metadata.ClusterID,
			"last_updated": topology.Metadata.LastUpdated,
			"version":      "1.0.0",
		},
	}

	return response
}

func main() {
	configPath := flag.String("config", "configs/uptimefoundry.example.yaml", "Path to UptimeFoundry YAML configuration file")
	mcpStdio := flag.Bool("mcp", false, "Run Model Context Protocol server over stdio")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	logger.Info("starting uptimefoundry control plane",
		slog.String("version", version),
		slog.String("build_time", buildTime),
		slog.String("config", *configPath),
	)

	cfg, err := config.Load(*configPath)
	if err != nil {
		logger.Error("failed to load configuration", slog.Any("error", err))
		os.Exit(1)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Initialize Storage and Graph Engine
	var (
		db              *postgres.DB
		resourceRepo    *postgres.ResourceRepository
		discoveryRepo   *postgres.DiscoveryRepository
		graphEngine     graph.GraphEngine
		topTraverser    *traverser.TopologyTraverser
		discoveryRunner *adapters.Runner
		topologyService *topology.TopologyService
	)

	if cfg.Database.DSN != "" {
		dbInstance, err := postgres.New(ctx, &cfg.Database, logger)
		if err != nil {
			logger.Warn("database connection failed; starting in offline mode",
				slog.Any("error", err),
			)
		} else {
			db = dbInstance
			defer db.Close()
			logger.Info("connected to postgresql metadata engine")

			if err := db.Migrate(ctx); err != nil {
				logger.Error("failed to run database migrations", slog.Any("error", err))
			} else {
				logger.Info("database migrations verified")
			}

			if db.HasAGE && cfg.Database.Extensions.AGE.Enabled {
				graphEngine = age.New(db.Pool, cfg.Database.Extensions.AGE.GraphName, logger)
				logger.Info("selected primary graph engine", slog.String("engine", graphEngine.Name()))
			} else {
				graphEngine = fallback.New(db.Pool, logger)
				logger.Info("selected fallback graph engine", slog.String("engine", graphEngine.Name()))
			}

			resourceRepo = postgres.NewResourceRepository(db, graphEngine, logger)
			discoveryRepo = postgres.NewDiscoveryRepository(db)
			agentRepo = postgres.NewAgentRepository(db.Pool)
			relationshipRepo = postgres.NewRelationshipRepository(db.Pool)
			userRepo = postgres.NewUserRepository(db.Pool, logger)
			topTraverser = traverser.New(graphEngine, logger)

			// Opt-in initial admin bootstrap (no default/hardcoded password ever seeded)
			bootstrapEmail := os.Getenv("UPTIMEFOUNDRY_BOOTSTRAP_ADMIN_EMAIL")
			bootstrapPass := os.Getenv("UPTIMEFOUNDRY_BOOTSTRAP_ADMIN_PASSWORD")
			if bootstrapEmail != "" && bootstrapPass != "" {
				existing, listErr := userRepo.Get(ctx)
				if listErr == nil && len(existing) == 0 {
					if _, createErr := userRepo.Create(ctx, bootstrapEmail, bootstrapPass, string(models.RoleAdmin)); createErr != nil {
						logger.Error("failed to bootstrap initial admin user", slog.Any("error", createErr))
					} else {
						logger.Info("bootstrapped initial admin user", slog.String("email", bootstrapEmail))
					}
				}
			}

			// Initialize Topology Service
			topologyService = topology.NewTopologyService(agentRepo, relationshipRepo)

			// Setup Discovery Adapters
			var activeAdapters []adapters.DiscoveryAdapter
			if cfg.Discovery.Adapters.Host.Enabled {
				activeAdapters = append(activeAdapters, host.New(logger))
				logger.Info("registered discovery adapter", slog.String("adapter", "host"))
			}
			if cfg.Discovery.Adapters.Kubernetes.Enabled {
				k8sAdapter := k8sadapter.New(k8sadapter.Config{
					InCluster: cfg.Discovery.Adapters.Kubernetes.InCluster,
				}, logger)
				activeAdapters = append(activeAdapters, k8sAdapter)
				logger.Info("registered discovery adapter", slog.String("adapter", "kubernetes"))
			}
			if cfg.Discovery.Adapters.DockerSwarm.Enabled {
				dockerAdapter := dockeradapter.New(dockeradapter.Config{
					Host:       cfg.Discovery.Adapters.DockerSwarm.Host,
					APIVersion: cfg.Discovery.Adapters.DockerSwarm.APIVersion,
				}, logger)
				activeAdapters = append(activeAdapters, dockerAdapter)
				logger.Info("registered discovery adapter", slog.String("adapter", "docker_swarm"))
			}

			discoveryRunner = adapters.NewRunner(activeAdapters, resourceRepo, discoveryRepo, logger)

			// Background Discovery Scheduler
			if cfg.Discovery.Interval > 0 && len(activeAdapters) > 0 {
				go func() {
					ticker := time.NewTicker(cfg.Discovery.Interval)
					defer ticker.Stop()
					for {
						select {
						case <-ctx.Done():
							return
						case <-ticker.C:
							_, _ = discoveryRunner.RunAll(ctx, "")
						}
					}
				}()
			}
		}
	}

	// Initialize Agent CA & Ingestion Service (v1.3 Security Boundary)
	caCertPath := os.Getenv("UPTIMEFOUNDRY_AGENT_CA_CERT_PATH")
	caKeyPath := os.Getenv("UPTIMEFOUNDRY_AGENT_CA_KEY_PATH")
	agentCA, err := cpagent.LoadOrCreateCA(caCertPath, caKeyPath)
	if err != nil {
		logger.Error("failed to initialize agent ca", slog.Any("error", err))
		os.Exit(1) //nolint:gocritic // fatal startup failure; deferred cleanup is irrelevant when the process exits
	}
	if caCertPath == "" || caKeyPath == "" {
		logger.Warn("using ephemeral agent CA keypair; set UPTIMEFOUNDRY_AGENT_CA_CERT_PATH and UPTIMEFOUNDRY_AGENT_CA_KEY_PATH for persistence")
	}
	agentIngestion := cpagent.NewIngestionService(agentCA, resourceRepo, logger)
	var auditRepo *postgres.AuditRepo
	if db != nil {
		cpStore := postgres.NewControlPlaneStore(db)
		agentCA.SetStore(cpStore)
		agentIngestion.SetTaskStore(cpStore)
		auditRepo = postgres.NewAuditRepo(db)
		logger.Info("enabled persistent postgres control-plane CA/task store and audit event repository")
	}

	recordAudit := func(ctx context.Context, r *http.Request, action, resourceType, resourceID, outcome string, details map[string]any) {
		if auditRepo == nil {
			return
		}
		actor := "anonymous"
		if u, ok := r.Context().Value(cphttp.UserContextKey).(*models.User); ok && u != nil && u.Email != "" {
			actor = u.Email
		} else if claims, ok := r.Context().Value(cphttp.ClaimsContextKey).(*auth.JWTClaims); ok && claims != nil && claims.UserID != "" {
			actor = claims.UserID
		}
		if err := auditRepo.RecordEvent(ctx, &models.AuditEvent{
			Actor:        actor,
			Action:       action,
			ResourceType: resourceType,
			ResourceID:   resourceID,
			Outcome:      outcome,
			Details:      details,
		}); err != nil {
			logger.Warn("failed to persist audit event", slog.String("action", action), slog.Any("error", err))
		}
	}

	// Initialize Telemetry Providers
	var (
		metricsProvider telemetry.MetricsProvider
		logsProvider    telemetry.LogsProvider
	)

	if cfg.Telemetry.Metrics.Provider == "victoriametrics" {
		metricsProvider = victoriametrics.New(
			cfg.Telemetry.Metrics.VictoriaMetrics.QueryEndpoint,
			cfg.Telemetry.Metrics.VictoriaMetrics.QueryTimeout,
			cfg.Telemetry.Metrics.VictoriaMetrics.MaxSeries,
			logger,
		)
		logger.Info("initialized victoriametrics provider",
			slog.String("endpoint", cfg.Telemetry.Metrics.VictoriaMetrics.QueryEndpoint),
		)
	}

	if cfg.Telemetry.Logs.Provider == "loki" {
		logsProvider = loki.New(
			cfg.Telemetry.Logs.Loki.QueryEndpoint,
			cfg.Telemetry.Logs.Loki.QueryTimeout,
			logger,
		)
		logger.Info("initialized loki provider",
			slog.String("endpoint", cfg.Telemetry.Logs.Loki.QueryEndpoint),
		)
	}

	// Initialize JWT Manager (persistent RSA key file when configured, ephemeral key otherwise)
	var jwtManager *auth.JWTManager
	if cfg.Security.JWT.PrivateKeyPath != "" {
		jwtManager, err = auth.NewJWTManagerWithKeyFile(cfg.Security.JWT.PrivateKeyPath)
		if err != nil {
			logger.Error("failed to initialize persistent JWT manager",
				slog.String("key_path", cfg.Security.JWT.PrivateKeyPath),
				slog.Any("error", err),
			)
			os.Exit(1)
		}
		logger.Info("initialized persistent JWT manager", slog.String("key_path", cfg.Security.JWT.PrivateKeyPath))
	} else {
		jwtManager, err = auth.NewJWTManager()
		if err != nil {
			logger.Error("failed to create JWT manager", slog.Any("error", err))
			os.Exit(1)
		}
		logger.Warn("using ephemeral RSA key for JWT signing; set security.jwt.private_key_path or UPTIMEFOUNDRY_JWT_PRIVATE_KEY_PATH for persistence")
	}
	jwtManager.SetTokenTTLs(cfg.Security.JWT.AccessTokenTTL, cfg.Security.JWT.RefreshTokenTTL)

	// Persist hashed refresh tokens in PostgreSQL when connected
	if db != nil {
		jwtManager.SetRefreshTokenStore(postgres.NewRefreshTokenRepository(db.Pool))
		logger.Info("enabled persistent postgres refresh token store")
	}

	jwtAuthMiddleware := cphttp.NewJWTAuthMiddleware(jwtManager, userRepo, logger)
	jwtAuthMiddleware.SetStaticToken(cfg.Security.AuthToken)
	logger.Info("initialized unified jwt/token auth middleware")

	// Initialize Knowledge & Incident Repositories
	var (
		knowledgeRepo *postgres.KnowledgeRepo
		incidentRepo  *postgres.IncidentRepo
	)
	if db != nil {
		knowledgeRepo = postgres.NewKnowledgeRepo(db, logger)
		incidentRepo = postgres.NewIncidentRepo(db, logger)
		agentIngestion.SetRemediationRepo(incidentRepo)
	}

	// Initialize Embeddings Provider
	var embedder embeddings.Provider
	if cfg.RAG.EmbeddingProvider == "local_tei" && cfg.RAG.EmbeddingEndpoint != "" {
		embedder = embeddings.NewHTTPProvider(cfg.RAG.EmbeddingEndpoint, 768)
	} else {
		embedder = embeddings.NewMockProvider(768)
	}

	// Initialize GraphRAG Engine & Document Indexer
	graphRAGEngine := graphrag.NewEngine(resourceRepo, knowledgeRepo, embedder, logger)
	docIndexer := indexer.NewIndexer(embedder, knowledgeRepo, logger)

	// Initialize Evidence Correlator & AI Investigator
	evidenceCorrelator := correlator.NewCorrelator(resourceRepo, metricsProvider, logsProvider, graphRAGEngine, logger)
	aiInvestigator := ai.NewInvestigator(cfg.AI, evidenceCorrelator, incidentRepo, incidentRepo, incidentRepo, logger)

	// Resolve MCP auth token from environment rather than using the secret ref string as a literal token.
	mcpAuthToken := os.Getenv("UPTIMEFOUNDRY_MCP_AUTH_TOKEN")
	if mcpAuthToken == "" {
		mcpAuthToken = cfg.Security.AuthToken
	}
	if mcpAuthToken == "" {
		logger.Warn("MCP gateway HTTP transport is unconfigured and will reject all requests (fail closed); "+
			"set UPTIMEFOUNDRY_MCP_AUTH_TOKEN or security.auth_token to enable it. Stdio MCP (-mcp) is unaffected.",
			slog.String("component", "mcp-gateway"),
		)
	}

	// Initialize MCP Server Gateway
	mcpServer := mcpserver.NewServer(
		mcpserver.Config{
			AuthToken: mcpAuthToken,
		},
		resourceRepo,
		incidentRepo,
		incidentRepo,
		knowledgeRepo,
		metricsProvider,
		logsProvider,
		graphRAGEngine,
		logger,
	)

	// Handle Stdio mode for MCP if requested
	if *mcpStdio {
		if err := mcpServer.RunStdio(ctx, os.Stdin, os.Stdout); err != nil {
			logger.Error("mcp stdio session terminated", slog.Any("error", err))
		}
		return
	}

	// Background indexer for configured runbook sources
	if cfg.RAG.Enabled && knowledgeRepo != nil {
		for _, src := range cfg.RAG.Sources {
			go func(sourcePath, sourceType string) {
				count, err := docIndexer.IndexDirectory(ctx, sourcePath, models.KnowledgeSourceType(sourceType))
				if err != nil {
					logger.Debug("initial knowledge index sweep", slog.String("path", sourcePath), slog.Any("error", err))
				} else {
					logger.Info("indexed knowledge directory", slog.String("path", sourcePath), slog.Int("chunks", count))
				}
			}(src.Path, src.Type)
		}
	}

	mux := http.NewServeMux()
	metricsCollector := cphttp.NewMetricsCollector()

	// Health and Status Endpoints
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "alive"})
	})

	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		ready := true
		details := map[string]any{
			"status": "ready",
		}

		if db != nil {
			if err := db.Ping(r.Context()); err != nil {
				ready = false
				details["database"] = "unhealthy"
			} else {
				details["database"] = "connected"
				details["apache_age"] = db.HasAGE
				details["pgvector"] = db.HasVector
				if graphEngine != nil {
					details["graph_engine"] = graphEngine.Name()
				}
			}
		} else {
			details["database"] = "disconnected"
		}

		if !ready {
			w.WriteHeader(http.StatusServiceUnavailable)
		} else {
			w.WriteHeader(http.StatusOK)
		}
		_ = json.NewEncoder(w).Encode(details)
	})

	mux.HandleFunc("/api/v1/version", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"version":    version,
			"build_time": buildTime,
			"runtime":    "go",
		})
	})

	mux.HandleFunc("/api/v1/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		status := map[string]any{
			"version":    version,
			"discovery":  cfg.Discovery.Interval.String(),
			"telemetry":  cfg.Telemetry.Metrics.Provider,
			"ebpf":       cfg.EBPF.Enabled,
			"rag":        cfg.RAG.Enabled,
			"mcp_server": cfg.MCP.Server.Enabled,
		}
		if graphEngine != nil {
			status["graph_engine"] = graphEngine.Name()
		}
		_ = json.NewEncoder(w).Encode(status)
	})

	authEnabled := userRepo != nil || cfg.Security.AuthToken != ""
	requireRoles := func(roles []models.UserRole, h http.HandlerFunc) http.Handler {
		if !authEnabled {
			return h
		}
		return jwtAuthMiddleware.RequireRole(roles...)(h)
	}
	adminOnly := func(h http.HandlerFunc) http.Handler {
		return requireRoles([]models.UserRole{models.RoleAdmin}, h)
	}
	operatorOrAdmin := func(h http.HandlerFunc) http.Handler {
		return requireRoles([]models.UserRole{models.RoleAdmin, models.RoleOperator}, h)
	}

	// Discovery Endpoints (POST requires operator/admin; GET allowed for viewer+)
	mux.Handle("/api/v1/discovery/runs", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		if r.Method == http.MethodPost {
			operatorOrAdmin(func(w http.ResponseWriter, r *http.Request) {
				if discoveryRunner == nil {
					http.Error(w, `{"error":"discovery runner unavailable"}`, http.StatusServiceUnavailable)
					return
				}
				envID := r.URL.Query().Get("environment_id")
				run, err := discoveryRunner.RunAll(r.Context(), envID)
				if err != nil {
					http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
					return
				}
				_ = json.NewEncoder(w).Encode(run)
			}).ServeHTTP(w, r)
			return
		}

		if r.Method == http.MethodGet {
			if discoveryRepo == nil {
				http.Error(w, `{"error":"database unavailable"}`, http.StatusServiceUnavailable)
				return
			}
			envID := r.URL.Query().Get("environment_id")
			limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
			offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

			runs, err := discoveryRepo.ListRuns(r.Context(), envID, limit, offset)
			if err != nil {
				http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
				return
			}
			_ = json.NewEncoder(w).Encode(runs)
			return
		}

		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
	}))

	// Resource API Endpoints
	mux.HandleFunc("/api/v1/resources", func(w http.ResponseWriter, r *http.Request) {
		if resourceRepo == nil {
			http.Error(w, `{"error":"database unavailable"}`, http.StatusServiceUnavailable)
			return
		}

		envID := r.URL.Query().Get("environment_id")
		kind := models.ResourceKind(r.URL.Query().Get("kind"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

		resources, err := resourceRepo.ListResources(r.Context(), envID, kind, limit, offset)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resources)
	})

	// Topology & Blast Radius Endpoints
	mux.HandleFunc("/api/v1/topology/subgraph", func(w http.ResponseWriter, r *http.Request) {
		if resourceRepo == nil {
			http.Error(w, `{"error":"database unavailable"}`, http.StatusServiceUnavailable)
			return
		}

		rootID := r.URL.Query().Get("resource_id")
		if rootID == "" {
			http.Error(w, `{"error":"resource_id is required"}`, http.StatusBadRequest)
			return
		}
		hops, _ := strconv.Atoi(r.URL.Query().Get("hops"))
		if hops <= 0 {
			hops = 2
		}

		resources, rels, err := resourceRepo.GetTopologySubgraph(r.Context(), rootID, hops)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"root_id":       rootID,
			"hops":          hops,
			"resources":     resources,
			"relationships": rels,
		})
	})

	mux.HandleFunc("/api/v1/topology/blast-radius", func(w http.ResponseWriter, r *http.Request) {
		if topTraverser == nil {
			http.Error(w, `{"error":"traverser unavailable"}`, http.StatusServiceUnavailable)
			return
		}

		rootID := r.URL.Query().Get("resource_id")
		if rootID == "" {
			http.Error(w, `{"error":"resource_id is required"}`, http.StatusBadRequest)
			return
		}
		hops, _ := strconv.Atoi(r.URL.Query().Get("hops"))
		if hops <= 0 {
			hops = 2
		}

		report, err := topTraverser.ComputeBlastRadius(r.Context(), rootID, hops)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(report)
	})

	// Topology Graph Endpoint - Returns topology in graph/tree format
	mux.HandleFunc("/api/v1/topology", func(w http.ResponseWriter, r *http.Request) {
		if topologyService == nil {
			http.Error(w, `{"error":"topology service unavailable"}`, http.StatusServiceUnavailable)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}

		// Parse query parameters
		format := r.URL.Query().Get("format")
		if format == "" {
			format = "graph" // default to graph format
		}

		depthStr := r.URL.Query().Get("depth")
		depth := 2 // default depth
		if depthStr != "" {
			if _, err := fmt.Sscanf(depthStr, "%d", &depth); err != nil {
				depth = 2
			}
			if depth < 1 {
				depth = 1
			}
			if depth > 10 {
				depth = 10
			}
		}

		// Get cluster ID from context or request
		clusterID := r.URL.Query().Get("cluster-id")
		if cid := r.Header.Get("X-Cluster-ID"); cid != "" {
			clusterID = cid
		}
		if clusterID == "" {
			clusterID = "default"
		}

		// Call topology service to get topology data
		topology, err := topologyService.GetTopology(r.Context(), clusterID, format, depth)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
			return
		}

		// Convert backend models to frontend format
		response := convertToTopologyResponse(topology)

		_ = json.NewEncoder(w).Encode(response)
	})

	// Telemetry Endpoints
	mux.HandleFunc("/api/v1/telemetry/metrics/query", func(w http.ResponseWriter, r *http.Request) {
		if metricsProvider == nil {
			http.Error(w, `{"error":"metrics provider unavailable"}`, http.StatusServiceUnavailable)
			return
		}

		var req struct {
			Query string    `json:"query"`
			Time  time.Time `json:"time"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request json"}`, http.StatusBadRequest)
			return
		}

		result, err := metricsProvider.QueryInstant(r.Context(), req.Query, req.Time)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(result)
	})

	mux.HandleFunc("/api/v1/telemetry/logs/query", func(w http.ResponseWriter, r *http.Request) {
		if logsProvider == nil {
			http.Error(w, `{"error":"logs provider unavailable"}`, http.StatusServiceUnavailable)
			return
		}

		var req telemetry.LogQuery
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request json"}`, http.StatusBadRequest)
			return
		}

		result, err := logsProvider.QueryLogs(r.Context(), req)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(result)
	})

	// Agent Control Plane Endpoints (v1.3)
	mux.HandleFunc("/api/v1/agent/enroll", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}

		var req struct {
			Token           string `json:"token"`
			HostFingerprint string `json:"host_fingerprint"`
			CSRPEM          string `json:"csr_pem"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request json"}`, http.StatusBadRequest)
			return
		}

		agentID, certPEM, expiresAt, err := agentCA.EnrollContext(r.Context(), req.Token, req.HostFingerprint, []byte(req.CSRPEM))
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusUnauthorized)
			return
		}

		_ = json.NewEncoder(w).Encode(map[string]any{
			"agent_id":        agentID,
			"certificate_pem": string(certPEM),
			"ca_cert_pem":     string(agentCA.CACertificatePEM()),
			"expires_at":      expiresAt,
		})
	})

	mux.HandleFunc("/api/v1/agent/message", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}

		var msg protocol.AgentMessage
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			http.Error(w, `{"error":"invalid message json"}`, http.StatusBadRequest)
			return
		}

		resp, err := agentIngestion.HandleMessage(r.Context(), &msg)
		if err != nil {
			switch {
			case errors.Is(err, cpagent.ErrUnenrolledAgent), errors.Is(err, cpagent.ErrMissingAgentID):
				http.Error(w, `{"error":"unauthorized agent"}`, http.StatusForbidden)
			default:
				http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
			}
			return
		}

		metricsCollector.IncrementAgentMessages()
		metricsCollector.SetActiveAgents(len(agentIngestion.ActiveAgents()))

		_ = json.NewEncoder(w).Encode(resp)
	})

	// /api/v1/agents is mounted below using agentsHandler (when DB is connected) or active in-memory agents.
	if agentRepo == nil {
		mux.HandleFunc("/api/v1/agents", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(agentIngestion.ActiveAgents())
		})
	}

	mux.Handle("/api/v1/agents/tokens", adminOnly(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}

		var req struct {
			EnvironmentID string `json:"environment_id"`
			MaxUses       int    `json:"max_uses"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.EnvironmentID == "" {
			req.EnvironmentID = "00000000-0000-0000-0000-000000000001"
		}
		if req.MaxUses <= 0 {
			req.MaxUses = 1
		}

		tok, err := agentCA.CreateBootstrapTokenContext(r.Context(), req.EnvironmentID, req.MaxUses, 24*time.Hour)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
			return
		}
		recordAudit(r.Context(), r, "agent.token.create", "enrollment_token", req.EnvironmentID, "success", map[string]any{"max_uses": req.MaxUses})
		_ = json.NewEncoder(w).Encode(map[string]any{
			"token":          tok,
			"environment_id": req.EnvironmentID,
			"max_uses":       req.MaxUses,
			"expires_in":     "24h",
		})
	}))

	// Knowledge & Operational RAG Endpoints (Milestone M6 & M6b)
	mux.HandleFunc("/api/v1/knowledge/search", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}
		if knowledgeRepo == nil {
			http.Error(w, `{"error":"knowledge store unavailable"}`, http.StatusServiceUnavailable)
			return
		}

		var req struct {
			Query         string   `json:"query"`
			ResourceKinds []string `json:"resource_kinds"`
			TopK          int      `json:"top_k"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request json"}`, http.StatusBadRequest)
			return
		}
		if req.TopK <= 0 {
			req.TopK = 5
		}

		var vec []float32
		if embedder != nil {
			vec, _ = embedder.Embed(r.Context(), req.Query)
		}

		var results []*models.KnowledgeSearchResult
		var err error
		if len(req.ResourceKinds) > 0 {
			results, err = knowledgeRepo.SearchWithTopologyFilter(r.Context(), vec, req.ResourceKinds, req.TopK, 0.5)
		} else {
			results, err = knowledgeRepo.SearchHybrid(r.Context(), req.Query, vec, req.TopK, 0.5)
		}

		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(results)
	})

	mux.Handle("/api/v1/knowledge/reindex", adminOnly(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}
		if docIndexer == nil {
			http.Error(w, `{"error":"indexer unavailable"}`, http.StatusServiceUnavailable)
			return
		}

		total := 0
		for _, src := range cfg.RAG.Sources {
			count, err := docIndexer.IndexDirectory(r.Context(), src.Path, models.KnowledgeSourceType(src.Type))
			if err != nil {
				logger.Warn("reindex error on path", slog.String("path", src.Path), slog.Any("error", err))
			} else {
				total += count
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "reindexed", "total_chunks": total})
	}))

	// Incidents & AI-Assisted Investigation Endpoints (Milestone M8)
	// POST /api/v1/incidents requires operator/admin; GET allowed for viewer+.
	mux.Handle("/api/v1/incidents", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if incidentRepo == nil {
			http.Error(w, `{"error":"incident repository unavailable"}`, http.StatusServiceUnavailable)
			return
		}

		if r.Method == http.MethodPost {
			operatorOrAdmin(func(w http.ResponseWriter, r *http.Request) {
				var inc models.Incident
				if err := json.NewDecoder(r.Body).Decode(&inc); err != nil {
					http.Error(w, `{"error":"invalid request json"}`, http.StatusBadRequest)
					return
				}
				if err := incidentRepo.CreateIncident(r.Context(), &inc); err != nil {
					http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
					return
				}
				recordAudit(r.Context(), r, "incident.create", "incident", inc.ID, "success", map[string]any{"severity": inc.Severity})
				_ = json.NewEncoder(w).Encode(inc)
			}).ServeHTTP(w, r)
			return
		}

		if r.Method == http.MethodGet {
			envID := r.URL.Query().Get("environment_id")
			status := models.IncidentStatus(r.URL.Query().Get("status"))
			limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
			offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

			incidents, err := incidentRepo.ListIncidents(r.Context(), envID, status, limit, offset)
			if err != nil {
				http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
				return
			}
			_ = json.NewEncoder(w).Encode(incidents)
			return
		}

		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
	}))

	// GET/PATCH/DELETE /api/v1/incidents/{id}
	mux.Handle("/api/v1/incidents/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		id := strings.TrimPrefix(r.URL.Path, "/api/v1/incidents/")
		if id == "" || id == "investigate" {
			http.Error(w, `{"error":"incident id is required"}`, http.StatusBadRequest)
			return
		}
		if incidentRepo == nil {
			http.Error(w, `{"error":"incident repository unavailable"}`, http.StatusServiceUnavailable)
			return
		}

		switch r.Method {
		case http.MethodGet:
			inc, err := incidentRepo.GetIncidentByID(r.Context(), id)
			if err != nil {
				http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(inc)

		case http.MethodPatch:
			operatorOrAdmin(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Status      models.IncidentStatus `json:"status"`
					Description *string               `json:"description"`
					Attributes  map[string]any        `json:"attributes"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					http.Error(w, `{"error":"invalid request json"}`, http.StatusBadRequest)
					return
				}
				inc, err := incidentRepo.UpdateIncident(r.Context(), id, req.Status, req.Description, req.Attributes)
				if err != nil {
					http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
					return
				}
				recordAudit(r.Context(), r, "incident.update", "incident", id, "success", map[string]any{"status": req.Status})
				_ = json.NewEncoder(w).Encode(inc)
			}).ServeHTTP(w, r)

		case http.MethodDelete:
			operatorOrAdmin(func(w http.ResponseWriter, r *http.Request) {
				if err := incidentRepo.DeleteIncident(r.Context(), id); err != nil {
					http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusNotFound)
					return
				}
				recordAudit(r.Context(), r, "incident.delete", "incident", id, "success", nil)
				w.WriteHeader(http.StatusNoContent)
			}).ServeHTTP(w, r)

		default:
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		}
	}))

	mux.Handle("/api/v1/incidents/investigate", operatorOrAdmin(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}
		if aiInvestigator == nil {
			http.Error(w, `{"error":"investigation engine unavailable"}`, http.StatusServiceUnavailable)
			return
		}

		var req struct {
			IncidentID string `json:"incident_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.IncidentID == "" {
			req.IncidentID = r.URL.Query().Get("incident_id")
		}
		if req.IncidentID == "" {
			http.Error(w, `{"error":"incident_id is required"}`, http.StatusBadRequest)
			return
		}

		inv, err := aiInvestigator.Investigate(r.Context(), req.IncidentID)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(inv)
	}))

	mux.HandleFunc("/api/v1/investigations", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if incidentRepo == nil {
			http.Error(w, `{"error":"investigation store unavailable"}`, http.StatusServiceUnavailable)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}
		id := r.URL.Query().Get("id")
		if id != "" {
			inv, err := incidentRepo.GetInvestigationByID(r.Context(), id)
			if err != nil {
				http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(inv)
			return
		}

		// List mode (no id): supports status/limit/offset like other list endpoints.
		status := r.URL.Query().Get("status")
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		items, total, err := incidentRepo.ListInvestigations(r.Context(), status, limit, offset)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"investigations": items,
			"total":          total,
			"hasNextPage":    offset+len(items) < total,
		})
	})

	mux.HandleFunc("/api/v1/remediations", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if incidentRepo == nil {
			http.Error(w, `{"error":"remediation store unavailable"}`, http.StatusServiceUnavailable)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}
		id := r.URL.Query().Get("id")
		if id != "" {
			rem, err := incidentRepo.GetProposalByID(r.Context(), id)
			if err != nil {
				http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(rem)
			return
		}
		status := models.RemediationStatus(r.URL.Query().Get("status"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		list, err := incidentRepo.ListProposals(r.Context(), status, limit, offset)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(list)
	})

	mux.Handle("/api/v1/remediations/reject", adminOnly(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}
		if incidentRepo == nil {
			http.Error(w, `{"error":"remediation store unavailable"}`, http.StatusServiceUnavailable)
			return
		}
		actor := ""
		if u, ok := r.Context().Value(cphttp.UserContextKey).(*models.User); ok && u != nil && u.Email != "" {
			actor = u.Email
		} else if claims, ok := r.Context().Value(cphttp.ClaimsContextKey).(*auth.JWTClaims); ok && claims != nil && claims.UserID != "" {
			actor = claims.UserID
		}
		var req struct {
			ID     string `json:"id"`
			Reason string `json:"reason"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" {
			http.Error(w, `{"error":"id is required"}`, http.StatusBadRequest)
			return
		}
		if err := incidentRepo.RejectProposal(r.Context(), req.ID, actor, req.Reason); err != nil {
			recordAudit(r.Context(), r, "remediation.reject", "remediation", req.ID, "failure", map[string]any{"error": err.Error()})
			http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusBadRequest)
			return
		}
		recordAudit(r.Context(), r, "remediation.reject", "remediation", req.ID, "success", map[string]any{"reason": req.Reason})
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "rejected", "id": req.ID, "rejected_by": actor})
	}))

	mux.Handle("/api/v1/remediations/cancel", adminOnly(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}
		if incidentRepo == nil {
			http.Error(w, `{"error":"remediation store unavailable"}`, http.StatusServiceUnavailable)
			return
		}
		actor := ""
		if u, ok := r.Context().Value(cphttp.UserContextKey).(*models.User); ok && u != nil && u.Email != "" {
			actor = u.Email
		} else if claims, ok := r.Context().Value(cphttp.ClaimsContextKey).(*auth.JWTClaims); ok && claims != nil && claims.UserID != "" {
			actor = claims.UserID
		}
		var req struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" {
			http.Error(w, `{"error":"id is required"}`, http.StatusBadRequest)
			return
		}
		if err := incidentRepo.CancelProposal(r.Context(), req.ID, actor); err != nil {
			recordAudit(r.Context(), r, "remediation.cancel", "remediation", req.ID, "failure", map[string]any{"error": err.Error()})
			http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusBadRequest)
			return
		}
		recordAudit(r.Context(), r, "remediation.cancel", "remediation", req.ID, "success", nil)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "cancelled", "id": req.ID, "cancelled_by": actor})
	}))

	mux.Handle("/api/v1/remediations/approve", adminOnly(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}
		if incidentRepo == nil {
			http.Error(w, `{"error":"remediation store unavailable"}`, http.StatusServiceUnavailable)
			return
		}

		// Fail closed when no remediation signing key is configured (never use a public default key)
		signingKey := []byte(cfg.Security.Remediation.SecretKey)
		if len(signingKey) == 0 {
			logger.Error("remediation signing key is not configured; refusing to approve or sign task")
			http.Error(w, `{"error":"remediation signing key not configured"}`, http.StatusInternalServerError)
			return
		}

		// Derive approver identity strictly from authenticated request context (never request body)
		approver := ""
		if u, ok := r.Context().Value(cphttp.UserContextKey).(*models.User); ok && u != nil && u.Email != "" {
			approver = u.Email
		} else if claims, ok := r.Context().Value(cphttp.ClaimsContextKey).(*auth.JWTClaims); ok && claims != nil && claims.UserID != "" {
			approver = claims.UserID
		}
		if approver == "" {
			http.Error(w, `{"error":"unauthorized: authenticated approver identity required"}`, http.StatusUnauthorized)
			return
		}

		var req struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request json"}`, http.StatusBadRequest)
			return
		}
		if req.ID == "" {
			http.Error(w, `{"error":"id is required"}`, http.StatusBadRequest)
			return
		}

		newStatus, err := incidentRepo.ApproveProposalWithPolicy(r.Context(), req.ID, approver, cfg.Security.Remediation.RequireTwoPersonApproval)
		if err != nil {
			recordAudit(r.Context(), r, "remediation.approve", "remediation", req.ID, "denied", map[string]any{"error": err.Error()})
			http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusBadRequest)
			return
		}
		if newStatus == models.RemediationPendingSecondApproval {
			recordAudit(r.Context(), r, "remediation.approve.first", "remediation", req.ID, "success", map[string]any{"approver": approver})
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":      string(newStatus),
				"id":          req.ID,
				"approved_by": approver,
				"queued":      false,
				"message":     "first approval recorded; second distinct admin approval required",
			})
			return
		}

		// Retrieve approved proposal
		rem, err := incidentRepo.GetProposalByID(r.Context(), req.ID)
		if err != nil {
			logger.Error("failed to load approved remediation proposal", slog.Any("error", err))
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "approved", "id": req.ID})
			return
		}

		target := ""
		if t, ok := rem.Parameters["target"].(string); ok {
			target = t
		}
		agentID := ""
		if a, ok := rem.Parameters["agent_id"].(string); ok {
			agentID = a
		}

		params := make(map[string]string)
		for k, v := range rem.Parameters {
			params[k] = fmt.Sprintf("%v", v)
		}

		signedTask := actuator.SignedActionTask{
			TaskID:     rem.ID,
			ActionType: rem.ActionType,
			Target:     target,
			Parameters: params,
			ApprovedBy: approver,
			IssuedAt:   time.Now().UTC(),
			ExpiresAt:  time.Now().UTC().Add(10 * time.Minute),
			DryRun:     false,
		}
		if dry, ok := rem.Parameters["dry_run"].(bool); ok {
			signedTask.DryRun = dry
		}
		actuator.SignTaskHMAC(&signedTask, signingKey)

		taskPayload := &protocol.TaskPayload{
			TaskID:     signedTask.TaskID,
			TaskType:   signedTask.ActionType,
			Target:     signedTask.Target,
			Parameters: signedTask.Parameters,
			ApprovedBy: signedTask.ApprovedBy,
			IssuedAt:   signedTask.IssuedAt,
			ExpiresAt:  signedTask.ExpiresAt,
			DryRun:     signedTask.DryRun,
			Signature:  signedTask.Signature,
		}

		routedAgent, queueErr := agentIngestion.QueueTaskContext(r.Context(), agentID, taskPayload)
		if queueErr != nil {
			recordAudit(r.Context(), r, "remediation.approve", "remediation", req.ID, "failure", map[string]any{"error": queueErr.Error()})
			http.Error(w, fmt.Sprintf(`{"error":%q}`, queueErr.Error()), http.StatusInternalServerError)
			return
		}
		recordAudit(r.Context(), r, "remediation.approve", "remediation", req.ID, "success", map[string]any{
			"approved_by":  approver,
			"target_agent": routedAgent,
			"action_type":  rem.ActionType,
		})

		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "approved",
			"id":           req.ID,
			"approved_by":  approver,
			"target_agent": routedAgent,
			"action_type":  rem.ActionType,
			"queued":       true,
		})
	}))

	// Convenience endpoint for log queries (/metrics is served by MetricsMiddleware)
	if logsProvider != nil {
		mux.HandleFunc("/logs", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")

			limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
			if limit <= 0 {
				limit = 100
			}

			endTime := time.Now()
			startTime := endTime.Add(-1 * time.Hour)

			// Callers may override the LogQL selector; default to the standard job label.
			logql := r.URL.Query().Get("query")
			if logql == "" {
				logql = `{job="loki"}`
			}

			req := telemetry.LogQuery{
				Query: logql,
				Start: startTime,
				End:   endTime,
				Limit: limit,
			}

			result, err := logsProvider.QueryLogs(r.Context(), req)
			if err != nil {
				http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
				return
			}

			entries := make([]map[string]any, 0, len(result.Entries))
			for _, e := range result.Entries {
				entries = append(entries, map[string]any{
					"timestamp": e.Timestamp.UTC().Format(time.RFC3339Nano),
					"message":   e.Line,
					"labels":    e.Labels,
				})
			}

			_ = json.NewEncoder(w).Encode(map[string]any{
				"entries": entries,
				"total":   len(entries),
			})
		})
	}

	// MCP Gateway Endpoints (Milestone M7) — route through mcpServer.HTTPHandler() so MCP auth middleware is always enforced.
	mux.Handle("/mcp/", http.StripPrefix("/mcp", mcpServer.HTTPHandler()))

	// Launch dedicated MCP SSE listener if configured on a separate port
	if cfg.MCP.Server.Enabled && cfg.MCP.Server.Transports.SSE.Enabled && cfg.MCP.Server.Transports.SSE.Port > 0 {
		sseAddr := fmt.Sprintf("127.0.0.1:%d", cfg.MCP.Server.Transports.SSE.Port)
		go func() {
			logger.Info("starting dedicated mcp sse server", slog.String("addr", sseAddr))
			if err := mcpServer.RunHTTP(ctx, sseAddr); err != nil && err != http.ErrServerClosed {
				logger.Error("mcp sse server error", slog.Any("error", err))
			}
		}()
	}

	// Initialize users handler with real RS256 JWT issuance and rotating refresh tokens.
	// /api/v1/users/auth and /api/v1/users/refresh are public; /api/v1/users requires admin role.
	if userRepo != nil {
		usersHandler := cphttp.NewUsersHandlerWithJWT(userRepo, jwtManager)
		mux.Handle("/api/v1/users", adminOnly(func(w http.ResponseWriter, r *http.Request) {
			usersHandler.ServeHTTP(w, r)
		}))
		mux.Handle("/api/v1/users/", usersHandler)
	}

	// Initialize agents handler (GET allowed for viewer+; POST/PATCH/DELETE require admin)
	if agentRepo != nil {
		agentsHandler := cphttp.NewAgentsHandler(agentRepo)
		mux.Handle("/api/v1/agents", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				adminOnly(func(w http.ResponseWriter, r *http.Request) {
					agentsHandler.ServeHTTP(w, r)
				}).ServeHTTP(w, r)
				return
			}
			agentsHandler.ServeHTTP(w, r)
		}))
		mux.Handle("/api/v1/agents/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				adminOnly(func(w http.ResponseWriter, r *http.Request) {
					agentsHandler.ServeHTTP(w, r)
				}).ServeHTTP(w, r)
				return
			}
			agentsHandler.ServeHTTP(w, r)
		}))
	}

	// Always initialize WebSocket server and mount /ws on the main control-plane mux (same origin/TLS/port).
	wsServer = ws.NewServer(
		ws.Config{
			Enabled:   cfg.WebSocket.Enabled,
			Host:      "127.0.0.1",
			Port:      cfg.WebSocket.Port,
			Heartbeat: cfg.WebSocket.Heartbeat,
		},
		topologyService,
		agentRepo,
		relationshipRepo,
		incidentRepo,
		logger,
	)
	wsServer.SetAllowedOrigins(cfg.WebSocket.AllowedOrigins)
	if userRepo != nil {
		wsServer.SetAuth(ws.NewWebSocketAuth(jwtManager, userRepo, logger))
	}
	wsServer.StartBackground(ctx)
	mux.HandleFunc("/ws", wsServer.HandleWS)

	// Issue short-lived single-use ticket for browser WebSocket authentication (POST /api/v1/ws/ticket)
	mux.HandleFunc("/api/v1/ws/ticket", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}
		res := ws.AuthResult{
			UserID: "anonymous",
			Role:   string(models.RoleViewer),
		}
		if claims, ok := r.Context().Value(cphttp.ClaimsContextKey).(*auth.JWTClaims); ok && claims != nil {
			res.UserID = claims.UserID
			res.Role = claims.Role
		}
		if u, ok := r.Context().Value(cphttp.UserContextKey).(*models.User); ok && u != nil {
			res.UserEmail = u.Email
		}
		ticket, expiresAt, err := wsServer.TicketStore().Issue(res, ws.DefaultTicketTTL)
		if err != nil {
			http.Error(w, `{"error":"failed to issue websocket ticket"}`, http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ticket":     ticket,
			"expires_at": expiresAt.UTC().Format(time.RFC3339),
		})
	})

	// Optionally launch dedicated WebSocket listener on a separate port if enabled in config
	if cfg.WebSocket.Enabled && cfg.WebSocket.Port > 0 {
		go func() {
			if err := wsServer.Start(ctx); err != nil && err != http.ErrServerClosed {
				logger.Error("WebSocket server error", slog.Any("error", err))
			}
		}()
	}

	// Build unified AuthN handler:
	// - /ws self-authenticates via ?ticket= or Bearer JWT inside wsServer.HandleWS
	// - /api/v1/agent/{enroll,message} use agent enrollment tokens / mTLS (not operator JWT)
	// - /mcp/ enforces mcpServer's own auth middleware
	// - All other routes enforce JWT + optional static token when userRepo or authToken is configured
	logger.Warn("agent message channel (/api/v1/agent/message) is not protected by transport-level authentication; "+
		"messages are only accepted from bootstrap-enrolled agent IDs. Terminate the control plane behind mTLS in production.",
		slog.String("component", "agent-channel"),
	)
	var authHandler http.Handler = mux
	if userRepo != nil || cfg.Security.AuthToken != "" {
		protected := jwtAuthMiddleware.Middleware(mux)
		authHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path
			if path == "/ws" || path == "/api/v1/agent/enroll" || path == "/api/v1/agent/message" || len(path) >= 5 && path[:5] == "/mcp/" {
				mux.ServeHTTP(w, r)
				return
			}
			protected.ServeHTTP(w, r)
		})
	} else {
		logger.Warn("control plane api authentication is disabled; configure database users or security.auth_token / UPTIMEFOUNDRY_AUTH_TOKEN in production")
	}

	server := &http.Server{
		Addr:              cfg.Server.ListenAddress,
		Handler:           metricsCollector.MetricsMiddleware(authHandler),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
	}

	stopChan := make(chan os.Signal, 1)
	signal.Notify(stopChan, os.Interrupt, syscall.SIGTERM)

	go func() {
		if cfg.Server.TLS.Enabled {
			logger.Info("https server listening (TLS enabled)",
				slog.String("addr", cfg.Server.ListenAddress),
				slog.String("cert_file", cfg.Server.TLS.CertFile),
			)
			if err := server.ListenAndServeTLS(cfg.Server.TLS.CertFile, cfg.Server.TLS.KeyFile); err != nil && err != http.ErrServerClosed {
				logger.Error("https server failed", slog.Any("error", err))
				os.Exit(1)
			}
			return
		}
		logger.Info("http server listening", slog.String("addr", cfg.Server.ListenAddress))
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("http server failed", slog.Any("error", err))
			os.Exit(1)
		}
	}()

	<-stopChan
	logger.Info("shutdown signal received; commencing graceful teardown")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	if err := wsServer.Stop(shutdownCtx); err != nil {
		logger.Warn("websocket server shutdown error", slog.Any("error", err))
	}
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("server shutdown failed", slog.Any("error", err))
	} else {
		logger.Info("server shutdown completed successfully")
	}
}
