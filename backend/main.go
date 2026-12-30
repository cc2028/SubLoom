package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"backend/internal/config"
	"backend/internal/handler"
	"backend/internal/logger"
	"backend/internal/middleware"
	"backend/internal/prober"
	"backend/internal/repository"
	"backend/internal/scheduler"

	"github.com/gin-gonic/gin"
)

func main() {
	cfg := config.Load()
	if logCloser, lerr := logger.Init(cfg.LogPath, 5, cfg.LogLevel); lerr != nil {
		slog.Warn("failed to initialize daily logger", "path", cfg.LogPath, "error", lerr)
	} else {
		defer logCloser.Close()
	}

	if cfg.AdminPasswordGenerated {
		slog.Info("generated random 8-char ADMIN_PASSWORD", "path", cfg.DataEnvPath, "password", cfg.AdminPassword)
	}

	if cfg.GinMode == "release" {
		gin.SetMode(gin.ReleaseMode)
	}

	store, err := repository.Open(cfg)
	if err != nil {
		slog.Error("failed to initialize sqlite store", "error", err)
		os.Exit(1)
	}

	sched := scheduler.New(store)
	sched.Start()
	defer sched.Stop()

	prb := prober.New(store)
	status := prb.Status()
	slog.Info("prober initialized", "mode", status.Mode, "mihomo_available", status.MihomoAvailable)

	r := gin.New()
	if err := r.SetTrustedProxies(middleware.DefaultTrustedProxies()); err != nil {
		slog.Warn("failed to set trusted proxies", "error", err)
	}
	r.Use(logger.GinSlogMiddleware(), gin.Recovery(), middleware.CORS(cfg.CORSOrigins))

	h := handler.New(store, sched, prb)
	h.RegisterRoutes(r)

	r.NoRoute(func(c *gin.Context) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		slog.Info("subloom backend listening", "version", config.Version, "addr", "http://0.0.0.0:"+cfg.Port, "env", cfg.AppEnv, "log_level", cfg.LogLevel, "db", cfg.DBPath, "cors", cfg.CORSOrigins)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("listen error", "error", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("shutting down server...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}
