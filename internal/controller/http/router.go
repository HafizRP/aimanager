package http

import (
	"database/sql"
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/rs/zerolog/log"

	"9router-gateway/internal/config"
	"9router-gateway/internal/controller/http/v1"
	"9router-gateway/internal/proxy"
	"9router-gateway/internal/repository"
	"9router-gateway/web"
)

// NewRouter assembles the HTTP router (composition root for handlers/proxy).
func NewRouter(cfg *config.Config, db *sql.DB, repo repository.Repository, h *v1.Handler, gwProxy *proxy.GatewayProxy) *chi.Mux {
	r := chi.NewRouter()

	// Middlewares
	r.Use(middleware.RequestID)
	// Echo the correlation ID on every response so clients can quote it when
	// reporting failures; the same value is persisted in request_logs.
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if rid := middleware.GetReqID(r.Context()); rid != "" {
				w.Header().Set("X-Request-Id", rid)
			}
			next.ServeHTTP(w, r)
		})
	})
	r.Use(middleware.RealIP)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			t1 := time.Now()
			defer func() {
				if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
					return
				}
				status := ww.Status()
				event := log.Info()
				if status >= 500 {
					event = log.Error()
				} else if status >= 400 {
					event = log.Warn()
				}
				event.
					Str("method", r.Method).
					Str("path", r.URL.Path).
					Str("request_id", middleware.GetReqID(r.Context())).
					Int("status", status).
					Int("bytes", ww.BytesWritten()).
					Dur("latency", time.Since(t1)).
					Str("ip", r.RemoteAddr).
					Msg("HTTP Request")
			}()
			next.ServeHTTP(ww, r)
		})
	})
	r.Use(middleware.Recoverer)
	r.Use(middleware.GetHead)

	// Security Headers Middleware
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
			w.Header().Set("Permissions-Policy", "geolocation=(), camera=(), microphone=()")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline' https://cdn.jsdelivr.net https://app.midtrans.com https://app.sandbox.midtrans.com; style-src 'self' 'unsafe-inline' https://cdn.jsdelivr.net https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com https://cdn.jsdelivr.net; img-src 'self' data: https:; connect-src 'self' https://app.midtrans.com https://app.sandbox.midtrans.com; frame-src https://app.midtrans.com https://app.sandbox.midtrans.com;")

			proto := r.Header.Get("X-Forwarded-Proto")
			host := r.Host
			isLocal := strings.HasPrefix(host, "localhost") ||
				strings.HasPrefix(host, "127.0.0.1") ||
				strings.HasPrefix(host, "100.") ||
				strings.HasPrefix(host, "192.168.") ||
				strings.HasPrefix(host, "10.")

			// If accessed via plain HTTP on public domain -> permanently redirect to HTTPS
			if proto == "http" && !isLocal {
				target := "https://" + host + r.URL.RequestURI()
				http.Redirect(w, r, target, http.StatusMovedPermanently)
				return
			}

			// Enforce HSTS for HTTPS connections
			if proto == "https" || r.TLS != nil {
				w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains; preload")
			}

			next.ServeHTTP(w, r)
		})
	})

	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token", "x-api-key"},
		AllowCredentials: false,
		MaxAge:           300,
	}))

	// Health Probes & Version Info
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	})
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := repo.Ping(r.Context()); err != nil {
			http.Error(w, "Database down", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("READY"))
	})
	r.Get("/version", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"version":"1.0.0","app":"AI Manager Gateway","status":"ok"}`))
	})

	// Static Assets from web/static
	staticFS, err := fs.Sub(web.FS, "static")
	if err == nil {
		r.Handle("/static/*", http.StripPrefix("/static/", http.FileServer(http.FS(staticFS))))
		// PWA: service worker must be served from root scope, manifest canonical URL.
		r.Handle("/sw.js", http.StripPrefix("/", http.FileServer(http.FS(staticFS))))
		r.Handle("/manifest.webmanifest", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/manifest+json")
			http.ServeFileFS(w, r, staticFS, "manifest.webmanifest")
		}))
		r.Handle("/favicon.ico", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.ServeFileFS(w, r, staticFS, "icons/favicon.ico")
		}))
		r.Handle("/robots.txt", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			http.ServeFileFS(w, r, staticFS, "robots.txt")
		}))
		r.Handle("/sitemap.xml", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			http.ServeFileFS(w, r, staticFS, "sitemap.xml")
		}))
		r.Handle("/llms.txt", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			http.ServeFileFS(w, r, staticFS, "llms.txt")
		}))
		r.Handle("/llms.md", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			http.ServeFileFS(w, r, staticFS, "llms.md")
		}))
		// OpenAPI spec for the public OpenAI/Anthropic-compatible surface (importable in Postman/Insomnia/Swagger).
		r.Handle("/openapi.json", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			http.ServeFileFS(w, r, staticFS, "openapi.json")
		}))
	}

	// Reverse Proxy / Gateway routes (OpenAI & Anthropic compatible API)
	r.HandleFunc("/v1", gwProxy.ServeHTTP)
	r.HandleFunc("/v1/*", gwProxy.ServeHTTP)
	r.HandleFunc("/api/v1", gwProxy.ServeHTTP)
	r.HandleFunc("/api/v1/*", gwProxy.ServeHTTP)

	// Public Auth, Registration, Landing & Webhook Routes
	r.Get("/", h.RootPage)
	r.Get("/landing", h.LandingPage)
	r.Get("/login", h.LoginPage)
	r.Post("/login", h.LoginPost)
	r.Get("/register", h.RegisterPage)
	r.Post("/register", h.RegisterPost)
	r.Post("/logout", h.LogoutPost)
	r.Post("/api/webhook/midtrans", h.MidtransWebhook)

	// Protected Web Dashboard Routes (Accessible by Authenticated Users)
	r.Group(func(authRouter chi.Router) {
		authRouter.Use(h.RequireAuth)
		authRouter.Use(h.ValidateCSRF)

		// Shared: Dashboard, Keys (self-scoped for user), Logs (self-scoped for user), Models (whitelist-scoped for user)
		authRouter.Get("/dashboard", h.DashboardPage)
		authRouter.Get("/api/stats", h.APIStats)
		authRouter.Get("/api/upstream/quotas", h.APIUpstreamQuotas)

		// Billing & Top-Up
		authRouter.Get("/billing", h.BillingPage)
		authRouter.Post("/api/billing/checkout", h.CheckoutSnap)
		authRouter.Get("/api/billing/export", h.ExportTransactions)

		// Keys (Scoped: Admin can manage all, Standard users manage their own)
		authRouter.Get("/keys", h.KeysPage)
		authRouter.Post("/keys", h.CreateKey)
		authRouter.Post("/keys/bulk", h.BulkKeysAction)
		authRouter.Post("/api/keys/bulk", h.BulkKeysAction)
		authRouter.Get("/api/keys/export", h.ExportKeys)
		authRouter.Post("/keys/{id}/clone", h.CloneKey)
		authRouter.Post("/api/keys/{id}/clone", h.CloneKey)
		authRouter.Post("/keys/{id}/rotate", h.RotateKey)
		authRouter.Post("/api/keys/{id}/rotate", h.RotateKey)
		authRouter.Post("/keys/{id}/edit", h.EditKey)
		authRouter.Post("/api/keys/{id}/edit", h.EditKey)
		authRouter.Put("/api/keys/{id}", h.UpdateKey)
		authRouter.Post("/keys/{id}/toggle", h.ToggleKeyStatus)
		authRouter.Post("/keys/{id}/delete", h.DeleteKey)
		authRouter.Post("/keys/{id}/reset-usage", h.ResetKeyUsage)
		authRouter.Post("/api/keys/{id}/reset-usage", h.ResetKeyUsage)
		authRouter.Get("/api/keys/{id}/stats", h.APIKeyStats)

		// Logs, Models, Settings
		authRouter.Get("/logs", h.LogsPage)
		authRouter.Get("/api/logs", h.APILogs)
		authRouter.Get("/api/logs/export", h.ExportLogs)
		authRouter.Get("/api/login-audits", h.APILoginAudits)
		authRouter.Get("/api/login-audits/export", h.ExportLoginAudits)
		authRouter.Get("/models", h.ModelsPage)
		authRouter.Get("/api/models/export", h.ExportModels)
		authRouter.Get("/api/models/alias", h.APIModelAliasesGet)
		authRouter.Get("/settings", h.SettingsPage)
		authRouter.Post("/settings/password", h.UpdatePasswordPost)

		// UI theme preference (dark/light) — persisted per gateway, any user
		authRouter.Get("/api/theme", h.GetTheme)
		authRouter.Post("/api/theme", h.SetTheme)

		// Workspace: Chat Playground & CLI Tools Setup Hub & Speed Benchmark
		authRouter.Get("/chat", h.ChatPage)
		authRouter.Get("/playground", h.ChatPage)
		authRouter.Get("/cli-tools", h.CLIToolsPage)
		authRouter.Get("/benchmark", h.BenchmarkPage)
		authRouter.Post("/api/benchmark/run", h.APIBenchmarkRun)
		authRouter.Post("/api/benchmark/export", h.APIBenchmarkExport)

		// Workspace: Request Replay Lab (observability — any authenticated user, self-scoped)
		authRouter.Get("/replay", h.ReplayPage)
		authRouter.Get("/api/replay/source", h.APIReplaySource)
		authRouter.Post("/api/replay/run", h.APIReplayRun)
		authRouter.Post("/api/replay/export", h.APIReplayExport)

		// Workspace: Skills, Endpoint Hub, Profile, Usage Analytics
		authRouter.Get("/skills", h.SkillsPage)
		// Skills Registry (admin CRUD + public raw API)
		authRouter.Get("/api/skills", h.APIListSkills)
		authRouter.Post("/api/skills", h.APICreateSkill)
		authRouter.Get("/api/skills/raw/{name}", h.APIGetSkillRaw)
		authRouter.Get("/api/skills/{id}", h.APIGetSkill)
		authRouter.Put("/api/skills/{id}", h.APIUpdateSkill)
		authRouter.Delete("/api/skills/{id}", h.APIDeleteSkill)
		authRouter.Get("/endpoint", h.EndpointPage)
		authRouter.Get("/api/endpoints/export", h.APIEndpointsExport)
		authRouter.Get("/profile", h.ProfilePage)
		authRouter.Post("/profile", h.UpdateProfilePost)
		authRouter.Post("/profile/sessions/revoke", h.RevokeProfileSession)
		authRouter.Post("/profile/sessions/revoke-others", h.RevokeOtherProfileSessions)
		authRouter.Post("/api/profile", h.APIUpdateProfile)
		authRouter.Get("/api/profile/login-audits/export", h.ExportOwnLoginAudits)
		authRouter.Get("/usage", h.UsagePage)
		authRouter.Get("/api/usage/stats", h.APIUsageStats)

		// Cache Analytics (self-service for users, full stats for admin)
		authRouter.Get("/cache-analytics", h.CacheAnalyticsPage)
		authRouter.Get("/api/cache/stats", h.APICacheStats)
		authRouter.Delete("/api/cache/stats", h.APICacheStats)

		// Admin-Only Routes (User Management & Administrative Overrides)
		authRouter.Group(func(adminOnly chi.Router) {
			adminOnly.Use(h.RequireAdmin)

			adminOnly.Get("/users", h.UsersPage)
			adminOnly.Get("/users/{id}", h.UserDetailPage)
			adminOnly.Get("/api/users/export", h.ExportUsers)
			adminOnly.Get("/api/users/{id}/login-audits", h.APIUserLoginAudits)
			adminOnly.Post("/users", h.CreateUser)
			adminOnly.Post("/users/{id}/edit", h.EditUser)
			adminOnly.Post("/users/{id}/password", h.ResetPassword)
			adminOnly.Post("/users/{id}/reset-usage", h.ResetUsage)
			adminOnly.Post("/users/{id}/toggle", h.ToggleUserStatus)
			adminOnly.Post("/users/{id}/revoke-sessions", h.RevokeUserSessions)
			adminOnly.Post("/users/{id}/delete", h.DeleteUser)

			// 9router Core: Upstream Providers Management
			adminOnly.Get("/providers", h.ProvidersPage)
			adminOnly.Post("/api/providers/toggle", h.APIProvidersToggle)
			adminOnly.Post("/api/providers/priority", h.APIProvidersPriority)
			adminOnly.Get("/api/providers/test", h.APIProvidersTest)
			adminOnly.Post("/api/providers/test", h.APIProvidersTest)
			adminOnly.Post("/api/providers/delete", h.APIProvidersDelete)
			adminOnly.Post("/api/providers/create", h.APIProvidersCreate)

			// 9router Core: Combos & Fallbacks
			adminOnly.Get("/combos", h.CombosPage)
			adminOnly.Post("/api/combos/create", h.APICombosCreate)
			adminOnly.Post("/api/combos/update", h.APICombosUpdate)
			adminOnly.Post("/api/combos/duplicate", h.APICombosDuplicate)
			adminOnly.Post("/api/combos/delete", h.APICombosDelete)

			// 9router Core: Token Saver, RTK, Provider Thinking, Caveman
			adminOnly.Get("/token-saver", h.TokenSaverPage)
			adminOnly.Post("/api/token-saver/save", h.APITokenSaverSave)

			// 9router Core: Managed service operations (Headroom, PXPipe, Translator)
			adminOnly.Get("/api/services/{service}/status", h.APIServiceStatus)
			adminOnly.Get("/api/services/{service}/stats", h.APIServiceStats)
			adminOnly.Post("/api/services/{service}/{action}", h.APIServiceAction)
			adminOnly.Post("/api/translator/translate", h.APITranslatorTranslate)

			// 9router Core: Proxy Pools
			adminOnly.Get("/proxy-pools", h.ProxyPoolsPage)
			adminOnly.Get("/api/proxy-pools/export", h.APIProxyPoolsExport)
			adminOnly.Post("/api/proxy-pools/create", h.APIProxyPoolsCreate)
			adminOnly.Post("/api/proxy-pools/delete", h.APIProxyPoolsDelete)
			adminOnly.Post("/api/proxy-pools/test", h.APIProxyPoolsTest)

			// 9router Core: Model Aliases CRUD
			adminOnly.Post("/api/models/alias", h.APIModelAliasSet)
			adminOnly.Delete("/api/models/alias", h.APIModelAliasDelete)
			adminOnly.Post("/api/models/alias/delete", h.APIModelAliasDelete)

			// Request log retention (admin)
		adminOnly.Get("/api/logs/retention", h.APILogRetention)
		adminOnly.Post("/api/logs/retention", h.APILogRetentionSave)
		adminOnly.Post("/api/logs/purge", h.APILogsPurge)

		// 9router Core: Quota overview & Console Log viewer
			adminOnly.Get("/quota", h.QuotaPage)
			adminOnly.Get("/console-log", h.ConsoleLogPage)
			adminOnly.Get("/api/console-logs", h.APIConsoleLogs)

			// 9router Core: Provider Nodes (self-hosted endpoints)
			adminOnly.Get("/nodes", h.NodesPage)
			adminOnly.Post("/api/nodes", h.APINodesCreate)
			adminOnly.Put("/api/nodes/{id}", h.APINodesUpdate)
			adminOnly.Delete("/api/nodes/{id}", h.APINodesDelete)
			adminOnly.Post("/api/nodes/validate", h.APINodesValidate)

			// 9router Core: MITM Bridge control
			adminOnly.Get("/mitm", h.MitmPage)
			adminOnly.Get("/api/mitm/status", h.APIMitmStatus)
			adminOnly.Post("/api/mitm/start", h.APIMitmStart)
			adminOnly.Post("/api/mitm/stop", h.APIMitmStop)
			adminOnly.Post("/api/mitm/dns", h.APIMitmDNS)

			// 9router Core: MCP registry + inspector
			adminOnly.Get("/mcp", h.MCPPage)
			adminOnly.Get("/api/mcp/registry", h.APIMCPRegistry)
			adminOnly.Post("/api/mcp/inspect", h.APIMCPInspect)

			// 9router Core: OAuth connect (Antigravity, Kiro Google/GitHub)
			adminOnly.Get("/api/oauth/{provider}/authorize", h.APIOAuthAuthorize)
			adminOnly.Post("/api/oauth/{provider}/exchange", h.APIOAuthExchange)

			// 9router Core: Media providers (TTS voice catalogs)
			adminOnly.Get("/media", h.MediaPage)
			adminOnly.Get("/api/media/voices", h.APIMediaVoicesGeneric)
			adminOnly.Get("/api/media/voices/{engine}", h.APIMediaVoices)

			// 9router Core: PXPipe full detail
			adminOnly.Get("/pxpipe", h.PxpipePage)
			adminOnly.Get("/api/pxpipe/logs", h.APIPxpipeLogs)
			adminOnly.Get("/api/pxpipe/health", h.APIPxpipeHealth)

			// 9router Core: Translator full
			adminOnly.Get("/translator", h.TranslatorPage)
			adminOnly.Post("/api/translator/send", h.APITranslatorSend)

			// 9router Core: CLI tool settings generators
			adminOnly.Get("/api/cli-tools/{tool}-settings", h.APICLIToolSettings)

			// 9router Core: Pricing display
			adminOnly.Get("/pricing", h.PricingPage)
			adminOnly.Get("/api/pricing", h.APIPricing)
			adminOnly.Post("/api/pricing/estimate", h.APIPricingEstimate)

			// 9router Core: system (version, machine keys)
			adminOnly.Get("/api/version", h.APICoreVersion)
			adminOnly.Get("/api/core-keys", h.APICoreKeys)

			// Overpower: upstream health, circuit breakers, anomaly radar, key budgets
			adminOnly.Get("/api/upstream/health", h.APIUpstreamHealth)
			adminOnly.Get("/api/upstream/circuit-breakers", h.APICircuitBreakers)
			adminOnly.Post("/api/upstream/circuit-breakers/reset", h.APICircuitBreakersResetAll)
			adminOnly.Post("/api/upstream/circuit-breakers/{name}/reset", h.APICircuitBreakerReset)
			adminOnly.Get("/radar", h.RadarPage)
			adminOnly.Get("/api/radar/events", h.APIRadarEvents)
			adminOnly.Get("/api/radar/export", h.APIRadarExport)
			adminOnly.Post("/api/keys/{id}/budget", h.APIKeyBudget)

			// Admin Billing Actions
			adminOnly.Post("/api/billing/manual-credit", h.ManualCreditTokens)
			adminOnly.Post("/settings/midtrans", h.UpdateMidtransPost)

			// Admin Upstream 9router Actions
			adminOnly.Post("/settings/upstream", h.UpdateUpstreamPost)
			adminOnly.Get("/api/upstream/test", h.TestUpstreamConnection)
		})
	})

	return r
}

// NewServer builds an http.Server bound to the config address with the assembled router.
func NewServer(cfg *config.Config, handler http.Handler) *http.Server {
	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	return &http.Server{
		Addr:         addr,
		Handler:      handler,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 0, // Streaming SSE requires no write timeout
		IdleTimeout:  120 * time.Second,
	}
}