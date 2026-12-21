package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // Embed IANA tzdata for alarm email timezones inside FROM scratch image.

	"wiredeck/pkg/env"

	"github.com/google/uuid"

	"wiredeck/pkg/api"
	"wiredeck/pkg/auth"
	"wiredeck/pkg/db"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/mailgopher"
	"wiredeck/pkg/sitecache"
	"wiredeck/pkg/telemetry"
	"wiredeck/pkg/valkey"
	"wiredeck/services/webview-engine/internal/alarm"
	"wiredeck/services/webview-engine/internal/engine"
	"wiredeck/services/webview-engine/internal/history"
	"wiredeck/services/webview-engine/internal/httpapi"
	"wiredeck/services/webview-engine/internal/models"
	"wiredeck/services/webview-engine/internal/ownership"
	"wiredeck/services/webview-engine/internal/provider"
	"wiredeck/services/webview-engine/migrations"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "run /readyz probe and exit")
	flag.Parse()

	internalAddr := env.Get("INTERNAL_ADDR", ":8081")
	bindSubnet := strings.TrimSpace(os.Getenv("BIND_SUBNET"))
	if *healthcheck {
		host := "127.0.0.1"
		if ip, err := api.ResolveSubnetIP(bindSubnet); err == nil && ip != "" {
			host = ip
		}
		os.Exit(telemetry.RunHealthcheck(telemetry.ReadyzURL(host, internalAddr)))
	}

	telemetry.SetupLogger("webview-engine", env.Get("LOG_LEVEL", "INFO"))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dbBundle, err := db.Connect(ctx, env.Must("DATABASE_URL"))
	if err != nil {
		slog.Error("database_connect_failed", "error", err)
		os.Exit(1)
	}
	defer dbBundle.Close()

	if err := dbBundle.RunMigrations(ctx, migrations.FS, "."); err != nil {
		slog.Error("database_migrations_failed", "error", err)
		os.Exit(1)
	}

	var vkClient *valkey.Client
	if vkAddr := strings.TrimSpace(os.Getenv("VALKEY_ADDR")); vkAddr != "" {
		vkClient, err = valkey.Connect(ctx, vkAddr, os.Getenv("VALKEY_PASSWORD"))
		if err != nil {
			// Valkey is an optimization/ephemeral layer; continue degraded using OLTP + in-memory fallbacks.
			slog.Error("valkey_connect_failed_continuing_degraded", "addr", vkAddr, "error", err)
			vkClient = nil
		} else {
			defer vkClient.Close()
			slog.Info("valkey_connected", "addr", vkAddr)
		}
	}

	internalToken := env.Must("INTERNAL_API_TOKEN")
	coreIAMClient := internalclient.NewHTTPClient(env.Must("CORE_IAM_INTERNAL_URL"), internalToken, 10*time.Second)

	devDirectDial := env.Bool("DEV_DIRECT_DIAL", false)
	graceDur := time.Duration(env.Int("INTERACTIVE_GRACE_MS", 30000)) * time.Millisecond
	idleTeardown := time.Duration(env.Int("DEVICE_IDLE_TEARDOWN_MS", 300000)) * time.Millisecond

	var svc *engine.Service
	var hub *engine.TelemetryHub
	var scheduler *engine.Scheduler
	var alarmEng *alarm.Engine

	cache := sitecache.New(coreIAMClient, func(siteID uuid.UUID, prev, cur internalclient.SiteRuntimeState) {
		if svc != nil && ((prev.IsActive && !cur.IsActive) || (prev.WebviewEnabled && !cur.WebviewEnabled)) {
			slog.Info("runtime_state_draining_webview", "site_id", siteID, "is_active", cur.IsActive, "webview_enabled", cur.WebviewEnabled)
			svc.DrainSite(siteID)
		}
		if alarmEng != nil && !cur.WebviewEnabled && (prev.WebviewEnabled || alarmEng.HasSiteActiveOrPending(siteID)) {
			dctx, dcancel := context.WithTimeout(context.Background(), 5*time.Second)
			alarmEng.DropSiteActiveAlarms(dctx, siteID)
			dcancel()
		}
		if prev.Status != "OFFLINE" && cur.Status == "OFFLINE" {
			if hub != nil {
				slog.Info("site_offline_marking_telemetry_stale", "site_id", siteID)
				hub.MarkSiteStale(siteID, "site tunnel offline")
			}
			if alarmEng != nil && cur.WebviewEnabled {
				fctx, fcancel := context.WithTimeout(context.Background(), 5*time.Second)
				alarmEng.FreezeSiteOffline(fctx, siteID)
				fcancel()
			}
		}
	})

	cache.SetValkey(vkClient)

	providers := provider.NewRegistry(
		provider.NewModbusTCPProvider(cache.GetRunnerAuth, devDirectDial, idleTeardown),
	)
	defer providers.Close()

	hub = engine.NewTelemetryHub(30*time.Second, func(siteID uuid.UUID, mappingIDs []uuid.UUID) {
		if scheduler != nil {
			scheduler.NotifySubscribed(siteID, mappingIDs)
		}
	})
	hub.SetValkey(vkClient)

	var owner ownership.Provider = ownership.SingleReplicaOwnership{}
	scheduler = engine.NewScheduler(dbBundle.Bun, providers, cache, hub, owner, graceDur, devDirectDial)
	svc = engine.NewService(dbBundle.Bun, providers, cache, hub, scheduler, devDirectDial)
	svc.SetValkey(vkClient)

	// Alarm engine (latch/re-arm state machine + MailGopher notifications + WS push)
	var mailer alarm.Mailer
	if mgURL := strings.TrimSpace(os.Getenv("MAILGOPHER_URL")); mgURL != "" {
		mailer = mailgopher.NewClient(mgURL)
		slog.Info("alarm_mailgopher_enabled", "url", mgURL)
	} else {
		slog.Warn("alarm_mailgopher_disabled_missing_MAILGOPHER_URL")
	}
	// Ordered background publisher so email lookup on acknowledged alarms never stalls Modbus polling.
	type alarmPublishMsg struct {
		siteID uuid.UUID
		evt    models.AlarmEvent
	}
	alarmPublishCh := make(chan alarmPublishMsg, 256)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case msg := <-alarmPublishCh:
				lctx, lcancel := context.WithTimeout(ctx, 1*time.Second)
				view := svc.ToEnrichedAlarmEventView(lctx, msg.evt)
				lcancel()
				hub.PublishAlarmEvent(msg.siteID, view)
			}
		}
	}()

	alarmEng = alarm.NewEngine(
		alarm.NewBunRepository(dbBundle.Bun, vkClient),
		mailer,
		cache.SiteName,
		func(siteID uuid.UUID, evt models.AlarmEvent) {
			select {
			case alarmPublishCh <- alarmPublishMsg{siteID: siteID, evt: evt}:
			default:
				hub.PublishAlarmEvent(siteID, svc.ToAlarmEventView(evt))
			}
		},
	)
	alarmEng.SetDeviceNameResolver(svc.ResolveDeviceName)
	if err := alarmEng.Start(ctx); err != nil {
		slog.Error("alarm_engine_start_failed", "error", err)
		os.Exit(1)
	}
	svc.SetMailer(mailer)
	svc.SetAlarmEngine(alarmEng)
	scheduler.AddSampleHook(func(sample engine.ValueSample, mapping models.RegisterMapping, _ *models.HistoryEntry) {
		alarmEng.EvaluateSample(ctx, mapping, sample.Quality, sample.Value, sample.Timestamp)
	})

	// Optional TimescaleDB history store + batched COPY ingester.
	// TSDB is NOT a hard boot dependency: if unreachable at startup, webview-engine still serves
	// live telemetry and alarms while retrying TSDB connection in the background.
	var tsdbMu sync.RWMutex
	var tsdbStore history.Store
	var histIngester *history.Ingester
	if tsdbURL := strings.TrimSpace(os.Getenv("TSDB_DATABASE_URL")); tsdbURL != "" {
		flushInterval := time.Duration(env.Int("HISTORY_FLUSH_MS", 1000)) * time.Millisecond
		flushRows := env.Int("HISTORY_FLUSH_ROWS", 500)
		maxBufferRows := env.Int("HISTORY_MAX_BUFFER_ROWS", flushRows*20)
		histIngester = history.NewIngesterWithCap(nil, flushInterval, flushRows, maxBufferRows)

		if st, err := history.NewTimescaleStore(ctx, tsdbURL); err != nil {
			slog.Error("tsdb_connect_failed_retrying_in_background", "error", err)
			go func() {
				retryTick := time.NewTicker(15 * time.Second)
				defer retryTick.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-retryTick.C:
						st, err := history.NewTimescaleStore(ctx, tsdbURL)
						if err != nil {
							slog.Warn("tsdb_reconnect_failed", "error", err)
							continue
						}
						tsdbMu.Lock()
						tsdbStore = st
						tsdbMu.Unlock()
						svc.SetHistoryStore(st)
						histIngester.SetStore(st)
						slog.Info("tsdb_reconnected_history_enabled")
						return
					}
				}
			}()
		} else {
			tsdbStore = st
			svc.SetHistoryStore(st)
			histIngester.SetStore(st)
			slog.Info("tsdb_history_enabled", "flush_ms", flushInterval.Milliseconds(), "flush_rows", flushRows, "max_buffer_rows", maxBufferRows)
		}

		scheduler.AddSampleHook(func(sample engine.ValueSample, _ models.RegisterMapping, he *models.HistoryEntry) {
			if he == nil || !he.IsActive || sample.Quality != engine.QualityGood || sample.Value == nil {
				return
			}
			pollSec := he.PollIntervalSeconds
			if lim := cache.GetSiteLimits(sample.SiteID); lim.MinHistoryPollSeconds != nil && pollSec < *lim.MinHistoryPollSeconds {
				pollSec = *lim.MinHistoryPollSeconds
			}
			histIngester.Record(sample.SiteID, sample.MappingID, sample.Timestamp, *sample.Value, pollSec)
		})
	} else {
		slog.Warn("tsdb_history_disabled_missing_TSDB_DATABASE_URL")
	}

	// Hourly maintenance: enforce per-entry history retention and sweep orphaned site data.
	go func() {
		maintTick := time.NewTicker(time.Hour)
		defer maintTick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-maintTick.C:
				svc.PruneExpiredHistory(ctx)
				svc.PurgeOldAlarmEvents(ctx)
				svc.PurgeOldWriteAudits(ctx)
				if known, ok := cache.AllSiteIDs(); ok {
					svc.SweepOrphanedSites(ctx, known)
				}
			}
		}
	}()

	readyCheck := func(rctx context.Context) error {
		if err := scheduler.CheckAlive(30 * time.Second); err != nil {
			return err
		}
		if err := dbBundle.Pool.Ping(rctx); err != nil {
			return err
		}
		if vkClient != nil {
			if err := vkClient.Ping(rctx); err != nil {
				slog.Warn("readyz_valkey_degraded", "error", err)
			}
		}
		tsdbMu.RLock()
		st := tsdbStore
		tsdbMu.RUnlock()
		if st != nil {
			if err := st.Ping(rctx); err != nil {
				slog.Warn("readyz_tsdb_degraded", "error", err)
			}
		}
		return nil
	}

	go func() {
		cache.SyncRuntimeStates(ctx)
		scheduler.PublishRuntime(ctx, vkClient)
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cache.SyncRuntimeStates(ctx)
				scheduler.PublishRuntime(ctx, vkClient)
			}
		}
	}()

	go scheduler.Run(ctx)

	verifier := auth.NewRemoteJWKSVerifier(env.Must("JWKS_URL"))

	publicAddr := env.Get("PUBLIC_ADDR", ":8080")
	publicSrv := &http.Server{
		Addr:              publicAddr,
		Handler:           httpapi.NewPublicRouter(svc, hub, verifier, cache, env.Bool("ENABLE_OPENAPI_DOCS", false)),
		ReadHeaderTimeout: 10 * time.Second,
	}
	internalSrv := &http.Server{
		Addr:              internalAddr,
		Handler:           httpapi.NewInternalRouter(svc, internalToken, readyCheck),
		ReadHeaderTimeout: 10 * time.Second,
	}

	publicLn, err := api.ListenOnSubnet(publicAddr, bindSubnet)
	if err != nil {
		slog.Error("public_listener_bind_failed", "addr", publicAddr, "bind_subnet", bindSubnet, "error", err)
		os.Exit(1)
	}
	internalLn, err := api.ListenOnSubnet(internalAddr, bindSubnet)
	if err != nil {
		slog.Error("internal_listener_bind_failed", "addr", internalAddr, "bind_subnet", bindSubnet, "error", err)
		os.Exit(1)
	}

	go func() {
		slog.Info("public_server_listening", "addr", publicLn.Addr().String(), "bind_subnet", bindSubnet)
		if err := publicSrv.Serve(publicLn); err != nil && err != http.ErrServerClosed {
			slog.Error("public_server_error", "error", err)
			stop()
		}
	}()

	go func() {
		slog.Info("internal_server_listening", "addr", internalLn.Addr().String(), "bind_subnet", bindSubnet)
		if err := internalSrv.Serve(internalLn); err != nil && err != http.ErrServerClosed {
			slog.Error("internal_server_error", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	slog.Info("shutting_down")

	// Dedicated bounded context per shutdown phase (paired with stop_grace_period: 30s)
	// so HTTP teardown cannot starve button pulse resets or the final history COPY flush.
	httpCtx, httpCancel := context.WithTimeout(context.Background(), 8*time.Second)
	_ = publicSrv.Shutdown(httpCtx)
	_ = internalSrv.Shutdown(httpCtx)
	httpCancel()

	pulseCtx, pulseCancel := context.WithTimeout(context.Background(), 8*time.Second)
	svc.WaitPulseResets(pulseCtx)
	pulseCancel()

	if histIngester != nil {
		histCtx, histCancel := context.WithTimeout(context.Background(), 8*time.Second)
		histIngester.Shutdown(histCtx)
		histCancel()
	}

	if alarmEng != nil {
		alarmCtx, alarmCancel := context.WithTimeout(context.Background(), 4*time.Second)
		alarmEng.Shutdown(alarmCtx)
		alarmCancel()
	}

	tsdbMu.RLock()
	st := tsdbStore
	tsdbMu.RUnlock()
	if st != nil {
		st.Close()
	}
	slog.Info("stopped_cleanly")
}
