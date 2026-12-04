package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"bita.invalid/clinic/api/internal/booking"
	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/config"
	"bita.invalid/clinic/api/internal/database"
	"bita.invalid/clinic/api/internal/media"
	"bita.invalid/clinic/api/internal/notifications"
	"bita.invalid/clinic/api/internal/platform"
	"bita.invalid/clinic/api/internal/sms"
	"bita.invalid/clinic/api/internal/transport"
)

func Main(component config.Component) int {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil)).With("component", component)
	cfg, err := config.Load(component)
	if err != nil {
		logger.Error("invalid configuration", "error", err.Error())
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, component, cfg, logger); err != nil {
		logger.Error("process stopped with error", "error", err.Error())
		return 1
	}
	return 0
}

func run(ctx context.Context, component config.Component, cfg config.Config, logger *slog.Logger) error {
	settings, enabled, err := platform.Load(cfg.Environment)
	if err != nil {
		return err
	}
	var check transport.Readiness
	var services *platform.Services
	if enabled {
		services, err = platform.Open(settings)
		if err != nil {
			return err
		}
		defer services.Close()
		check = services.Check
		if os.Getenv("BITA_REQUIRE_MIGRATED_SCHEMA") == "true" {
			startup, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := database.CheckSchema(startup, services.DB)
			if err == nil {
				err = services.Check(startup)
			}
			cancel()
			if err != nil {
				return err
			}
		}
		if cfg.Environment == "production" || cfg.Environment == "staging" {
			startup, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := database.CheckReleaseIdentity(startup, services.DB)
			cancel()
			if err != nil {
				return err
			}
		}
	}
	var handler http.Handler
	var checkout *booking.Checkout
	var smsWorker *notifications.Worker
	switch component {
	case config.API:
		router := transport.API(check)
		if err := registerIdentity(router, cfg.Environment, services); err != nil {
			return err
		}
		registerFoundation(router, cfg.Environment, services)
		handler = router
	case config.Worker:
		handler = transport.Worker(check)
		if os.Getenv("BITA_ENABLE_LIVE_EVENT_SMS") == "true" {
			client := sms.Kavenegar{Key: os.Getenv("BITA_KAVENEGAR_API_KEY"), Sender: os.Getenv("BITA_KAVENEGAR_SENDER")}
			if services == nil || client.Key == "" || client.Sender == "" ||
				cfg.Environment == "test" || os.Getenv("BITA_ENABLE_MOCK_SMS") == "true" || os.Getenv("BITA_ENABLE_MOCK_CAPTCHA") == "true" {
				return fmt.Errorf("live event SMS requires platform services, Kavenegar secrets and a non-fixture environment")
			}
			smsWorker = notifications.NewWorker(services.DB, client)
		}
		if services != nil {
			schedule, err := calendar.New(services.DB, nil)
			if err != nil {
				return err
			}
			settings, err := makePaymentSettings(services, nil, cfg.Environment)
			if err != nil {
				return err
			}
			checkout = makeCheckout(booking.New(services.DB, nil, schedule), settings)
		}
	default:
		return fmt.Errorf("unknown component")
	}

	listener, err := net.Listen("tcp", cfg.Address)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	server := &http.Server{
		Handler: handler, ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:  60 * time.Second,
		WriteTimeout: 30 * time.Second,
	}
	if component == config.Worker && services != nil {
		workerCtx, cancel := context.WithCancel(ctx)
		var jobs sync.WaitGroup
		jobs.Go(func() {
			media.NewVoiceWorker(services.DB, services.S3, services.Bucket()).Run(workerCtx, logger)
		})
		jobs.Go(func() {
			checkout.Run(workerCtx, logger)
		})
		if smsWorker != nil {
			jobs.Go(func() {
				smsWorker.Run(workerCtx, logger)
			})
		}
		defer func() {
			cancel()
			jobs.Wait()
		}()
	}
	logger.Info("started", "address", listener.Addr().String(), "environment", cfg.Environment)
	err = serve(ctx, server, listener, cfg.ShutdownTimeout)
	logger.Info("stopped")
	return err
}

func serve(ctx context.Context, server *http.Server, listener net.Listener, timeout time.Duration) error {
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()

	select {
	case err := <-served:
		return normalizeServeError(err)
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			return errors.Join(fmt.Errorf("shutdown: %w", err), server.Close())
		}
		return normalizeServeError(<-served)
	}
}

func normalizeServeError(err error) error {
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
