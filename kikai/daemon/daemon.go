package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"\n\t"sync"
)

type Component interface {
	Init(config interface{}) error
	Start() error
	Stop() error
}

// Run initializes the service before registering process signals, then performs
// one graceful shutdown when Start exits or SIGINT/SIGTERM is received.
func Run(component Component, config interface{}) {
	ctx := context.Background()
	envMode := os.Getenv("ENV_MODE")
	if !isValidEnvMode(envMode) {
		slog.Error("invalid environment mode", "ENV_MODE", envMode)
		return
	}
	if err := loadConfig(&config, envMode); err != nil {
		slog.Error("failed to load config", "cause", err)
		return
	}
	if err := component.Init(config); err != nil {
		slog.Error("failed to initialize service", "cause", err)
		return
	}

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(signals)
	stopped := make(chan struct{})
	go func() {
		sig := <-signals
		slog.Info("received shutdown signal", "signal", sig.String())
		if err := component.Stop(); err != nil {
			slog.Error("failed to stop service", "cause", err)
		}
		close(stopped)
	}()

	slog.Info("starting service", "ENV_MODE", envMode)
	if err := component.Start(); err != nil {
		slog.Error("service stopped with an error", "cause", err)
		select {
		case <-stopped:
			// Signal handler already initiated shutdown.
		default:
			if stopErr := component.Stop(); stopErr != nil {
				slog.Error("failed to stop service after startup error", "cause", stopErr)
			}
			close(stopped)
		}
	}
	<-stopped
	slog.Info("service stopped gracefully")
}

func isValidEnvMode(envMode string) bool {
	switch envMode {
	case "dev", "stg", "prod":
		return true
	default:
		return false
	}
}

func loadConfig(config interface{}, envMode string) error {
	file := fmt.Sprintf("./config/%s.json", envMode)
	jsonFile, err := os.Open(file)
	if err != nil {
		return fmt.Errorf("failed opening file [%s]: %w", file, err)
	}
	defer jsonFile.Close()
	jsonByte, err := io.ReadAll(jsonFile)
	if err != nil {
		return fmt.Errorf("failed reading file [%s]: %w", file, err)
	}
	if err := json.Unmarshal(jsonByte, config); err != nil {
		return fmt.Errorf("failed parsing config: %w", err)
	}
	return nil
}	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(signals)
	stopped := make(chan struct{})
	cancelSignalWait := make(chan struct{})
	var stopOnce sync.Once
	shutdown := func() {
		stopOnce.Do(func() {
			if err := component.Stop(); err != nil {
				slog.Error("failed to stop service", "cause", err)
			}
			close(stopped)
		})
	}
	go func() {
		select {
		case sig := <-signals:
			slog.Info("received shutdown signal", "signal", sig.String())
			shutdown()
		case <-cancelSignalWait:
			return
		}
	}()

	slog.Info("starting service", "ENV_MODE", envMode)
	if err := component.Start(); err != nil {
		slog.Error("service stopped with an error", "cause", err)
		shutdown()
		close(cancelSignalWait)
	}
	<-stopped
